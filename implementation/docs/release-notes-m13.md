# H2MP 1.0.0-m17.2 Release Candidate Notes - ACME Contact Email Validation Hotfix

## Release identifier and status

- **Version:** `1.0.0-m17.2`
- **Channel:** `standalone` (`h2mp-1.0.0-m17.2-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m17.2-linux-amd64`), Linux `amd64`.
- **Schema:** 20 (adds migrations `0018_multisub_schema`, `0019_commerce_schema`,
  `0020_retention_triggers_grants`; forward-only from schema 17).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m17.2`). Supersedes `1.0.0-m17.1`.
- **Baseline:** preserves all `1.0.0-m17.1` / `1.0.0-m17` features.

## What changed in 1.0.0-m17.2

- **SoosisVPN Phase 1A — multisubscription foundation:** users can hold
  multiple independent active subscriptions, each with its own credentials,
  cloned access-profile quota and isolated accounting; hard delete of one
  subscription cleans up its dependent records without affecting the user or
  other subscriptions. Adds internal multisubscription APIs/tests, migration
  `0018_multisub_schema`, commerce schema `0019_commerce_schema`, retention
  triggers/grants `0020_retention_triggers_grants`, plus the SoosisVPN design
  and audit documentation baseline (`docs/soosisvpn/`).
- **Fix ACME contact email validation/retry:** Let's Encrypt rejects ACME
  account contacts containing non-ASCII characters (for example an invisible
  RTL/bidi mark or Persian digit accidentally pasted into the email field):
  `ACME account registration failed: 400 ... contact email contains non-ASCII
  characters`. `install.sh` now requires an ASCII-only email address and the
  wizard validates `--email` before calling the panel API. The panel now
  validates ACME contacts with `acme.ValidateContactEmail` before creating an
  account or issuing certificates, and `ensureWizardACMEAccount` updates the
  stored reserved `wizard` account's contact email when a valid new address is
  supplied, so re-running the resumable installer heals a previously stored
  bad contact instead of failing forever.
- **Recovery for hosts that already stored the bad wizard account:** update
  `acme_accounts.contact_email` for the `wizard` row to the valid ASCII address
  (or use the new version) and re-run the installer/wizard with the ASCII email.
- **Tests:** added `TestValidateContactEmailRejectsNonASCIIAndMalformed` and
  `TestWizardACMEAccountContactEmailUpdatedOnResume`.

## Verification summary

- Full `go test ./... -count=1`, `go vet ./...`, `bash -n install.sh` PASS.
- Reproducible signed standalone/agent builds match with `DIFFERENCES=0`;
  bundle and public download verification PASS.

## Assets

- `h2mp-1.0.0-m17.2-linux-amd64.tar.gz` — standalone/control-plane bundle
  (includes `website/cloud-panah/`)
- `h2mp-agent-1.0.0-m17.2-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit, no website files)
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m17.1 Release Candidate Notes - Website Directory Permission Hotfix

## Release identifier and status

- **Version:** `1.0.0-m17.1`
- **Channel:** `standalone` (`h2mp-1.0.0-m17.1-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m17.1-linux-amd64`), Linux `amd64`.
- **Schema:** 17 (unchanged from `1.0.0-m17`).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m17.1`). Supersedes `1.0.0-m17`.
- **Baseline:** preserves all `1.0.0-m17` features (optional Manual DNS +
  HTTP-01 certificates, Cloud Panah website) and the pinned Hysteria 2 Core
  `v2.14.1`.

## What changed in 1.0.0-m17.1

- **Fix `h2mp-server` startup failure after TLS wiring**
  (`server: website files: lstat /usr/local/share/h2mp/cloud-panah: permission
  denied`): the installer runs with `umask 077`, so creating
  `/usr/local/share/h2mp/cloud-panah` also created the parent
  `/usr/local/share/h2mp` as `0700 root:root`. The unprivileged `h2mp` server
  user could not traverse it and `h2mp-server.service` restarted in a loop,
  causing the wizard's local HTTPS health check on `127.0.0.1:443` to report
  `connection refused`. `installWebsite` now explicitly creates/chmods the
  parent directory (`/usr/local/share/h2mp`) to `0755 root:root` on install and
  upgrade rollback restore.
- **Tests:** added `TestInstallWebsiteEnsuresTraversableParentDirectory` and
  `TestServeWebsiteHostRoutingAndTLS` (real TLS listener with website host
  routing, `/healthz`, panel-host routing, `/api` 404 on website host, and HTTP
  redirect listener).
- **Installer version:** `install.sh` VERSION/TAG bumped to `1.0.0-m17.1`.

## Verification summary

- Full `go test ./... -count=1`, `go vet ./...`, `bash -n install.sh` PASS.
- Reproducible signed standalone/agent builds from the clean pushed commit
  match with `DIFFERENCES=0`; bundle verification and public GitHub download
  verification PASS.

## Assets

- `h2mp-1.0.0-m17.1-linux-amd64.tar.gz` — standalone/control-plane bundle
  (includes `website/cloud-panah/`)
- `h2mp-agent-1.0.0-m17.1-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit, no website files)
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m17 Release Candidate Notes - Optional Manual DNS & HTTP-01 Certificates

## Release identifier and status

- **Version:** `1.0.0-m17`
- **Channel:** `standalone` (`h2mp-1.0.0-m17-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m17-linux-amd64`), Linux `amd64`.
- **Schema:** 17 (unchanged from `1.0.0-m16`).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m17`). Supersedes `1.0.0-m16`.
- **Baseline:** preserves all `1.0.0-m16` and earlier features and the pinned
  Hysteria 2 Core `v2.14.1`.

## What changed in 1.0.0-m17

- **Optional DNS configuration method:** the installer (`install.sh` and
  `h2mp-wizard`) now asks the operator to choose:
  1. **Cloudflare API** — existing automatic DNS record management and DNS-01
     certificate issuance (unchanged; a Cloudflare token is still used).
  2. **Manual DNS** — no Cloudflare account or token is required. The installer
     prints every required DNS record (`Type`, `Name`, `Value`, `TTL`, `Proxy`,
     `Purpose`), asks the operator to create them in their DNS provider and
     waits for/verifies public DNS propagation before continuing.
- **Manual DNS certificate issuance without Cloudflare:** certificates for
  hostnames pointing at this server (Standalone apex + panel, legacy panel
  hostname, Control Plane panel hostname) are issued with **ACME HTTP-01**
  through the regular ACME pipeline. In Control Plane-only mode the apex
  certificate (whose A/AAAA record points at the Remote Node) uses a
  manually-created `_acme-challenge.<apex>` TXT record (two-step manual DNS-01
  API endpoints) so the existing apex certificate/instance migration workflow
  still works without any DNS provider integration.
- **HTTP-01 renewal:** the panel's port-80 redirect listener now serves active
  ACME HTTP-01 challenge tokens in-process, so HTTP-01 certificates can renew
  automatically even though the redirect listener owns port 80.
- **Remote Node:** `h2mp-wizard enroll --node-side` and `install.sh` also ask
  for Cloudflare API vs Manual DNS for apex A/AAAA records. Manual mode prints
  the apex records and verifies propagation before continuing; no Cloudflare
  token is read.
- **API/CLI compatibility:** new `--dns-method cloudflare|manual` wizard flag;
  domain setup API accepts `dns_method=manual` without `dns_provider_id` and
  optional `http01_listen`; wizard panel-certificate API accepts
  `challenge=http01` without a DNS provider; new manual DNS-01 challenge
  prepare/complete endpoints. Existing Cloudflare requests without `dns_method`
  keep working unchanged (provider presence implies Cloudflare).
- **Tests:** added tests for manual DNS domain setup with HTTP-01 and
  propagation success/failure, panel-only manual DNS-01 apex certificate reuse,
  HTTP-01 panel certificate prerequisites, DNS resolution validation fixture
  success/mismatch/missing cases, external HTTP-01 token handling, wizard DNS
  method selection/helpers, wizard end-to-end manual standalone and
  Control Plane-only flows, and Remote Node manual apex DNS. Existing
  Cloudflare acceptance tests continue to pass.

## Verification summary

- Full `go test ./... -count=1` and `go vet ./...` PASS; `bash -n install.sh`
  PASS; targeted manual/Cloudflare DNS tests PASS.
- Reproducible signed standalone/agent builds from the clean pushed commit
  match with `DIFFERENCES=0`; bundle verification and public GitHub download
  verification PASS.

## Assets

- `h2mp-1.0.0-m17-linux-amd64.tar.gz` — standalone/control-plane bundle
  (includes `website/cloud-panah/`)
- `h2mp-agent-1.0.0-m17-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit, no website files)
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m16 Release Candidate Notes - Cloud Panah Static Website & Installer Integration

## Release identifier and status

- **Version:** `1.0.0-m16`
- **Channel:** `standalone` (`h2mp-1.0.0-m16-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m16-linux-amd64`), Linux `amd64`.
- **Schema:** 17 (unchanged from `1.0.0-m15.2`).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m16`). Supersedes `1.0.0-m15.2`.
- **Baseline:** preserves all `1.0.0-m15.2` and earlier features and the pinned
  Hysteria 2 Core `v2.14.1`.

## What changed in 1.0.0-m16

- **Cloud Panah static website:** added `cloud-panah/` (plain HTML/CSS/vanilla
  JS, Persian RTL, responsive) with a public landing page, pricing with
  monthly/yearly toggle, browser-local registration/login, dashboard, file
  manager (upload with 2 MB/s progress bar, download, preview, delete),
  categories, recent files, shared links, plans, profile/settings and password
  change. All state is browser-local (localStorage/IndexedDB); no backend,
  API or external network requests. The site intentionally contains no demo
  labels or fake seed data.
- **Release bundle:** standalone bundles now include
  `website/cloud-panah/{index.html,styles.css,app.js}`; agent bundles do not.
- **Installer/helper:** `installWebsite` copies signed website artifacts
  atomically to `/usr/local/share/h2mp/cloud-panah` on install/upgrade,
  snapshots/restores them on upgrade rollback, removes them on uninstall, and
  tolerates legacy bundles without website artifacts. New option
  `WebsiteRoot` (`DefaultWebsiteRoot`).
- **h2mp-server:** shared 443 listener selects the website certificate via SNI
  for the configured apex hostname and the panel certificate for all other
  hosts. Host-based routing serves static website files and `/healthz` on the
  website host (with `/api` and `/sub` returning 404) while all other hosts
  continue to the existing panel handler unchanged. Added flags
  `--website-dir`, `--website-host`, `--website-tls-cert`, `--website-tls-key`
  and env mappings `H2MP_SERVE_WEBSITE_*`; website config requires panel TLS
  and all four values together. Static handler rejects traversal/symlinks,
  sets security headers and CSP (self + data:/blob: for local previews).
- **Wizard:** in apex mode, writes the apex certificate/key to
  `/etc/h2mp/panel-tls/website.{crt,key}`, enables website flags only when
  website files are present at `/usr/local/share/h2mp/cloud-panah/index.html`,
  performs a local loopback HTTPS health check with the website Host header
  (`/healthz`) and reports the public check informationally.
- **Verification:** full Go tests, `go vet`, `bash -n install.sh`, and a
  62-check headless browser audit of the site served with the production CSP
  (public/auth/upload/download/preview/categories/search/share/plans/profile/
  settings/password/mobile/tablet, no console or CSP errors) PASS.
  **NOT VERIFIED:** a privileged fresh VPS install/reboot/real HTTPS run of the
  new website serving path was not performed in this environment; validate on
  a disposable host after release.

## Assets

- `h2mp-1.0.0-m16-linux-amd64.tar.gz` — standalone/control-plane bundle
  (includes `website/cloud-panah/`)
- `h2mp-agent-1.0.0-m16-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit, no website files)
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m15.2 Release Candidate Notes - No-CLI Server Selection & Mode-Aware DNS

## Release identifier and status

- **Version:** `1.0.0-m15.2`
- **Channel:** `standalone` (`h2mp-1.0.0-m15.2-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m15.2-linux-amd64`), Linux `amd64`.
- **Schema:** 17 (unchanged from `1.0.0-m15.1`).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m15.2`). Supersedes `1.0.0-m15.1`.
- **Baseline:** preserves all `1.0.0-m15.1` and earlier features and the pinned
  Hysteria 2 Core `v2.14.1`.

## What changed in 1.0.0-m15.2

- **No CLI required for Remote Node interfaces:** the Web Panel **Create
  instance** modal and the 7-step **Setup Wizard** now load servers and show a
  **Server** selector (`local` or enrolled Remote Node) and pass `server_id`
  to `POST /api/v1/instances`. On a Control Plane-only panel with no local
  Agent the form clearly states to enroll a Remote Node first and prevents
  creation without a target server.
- **Obfuscation password automation:** enabling Salamander/Gecko in the
  Interface editor generates a strong password automatically when no password
  was previously stored (the UI shows whether a stored password exists); the
  API also auto-generates a password when a redacted placeholder has no
  previous value instead of failing with `previous obfs password is
  unavailable`. Subscriptions automatically receive the generated password.
- **Control Plane-only DNS ownership:** Control Plane-only domain setup now
  creates only the panel A/AAAA records (and still issues the apex certificate
  for Hysteria2 on the Remote Node). The apex A/AAAA endpoint records are no
  longer created pointing at the panel server. Domain verification reflects
  `panel_only` and does not require apex DNS on the panel-only host.
- **Remote Node DNS ownership:** the Remote Node installer now asks for the
  configuration/apex domain and a Cloudflare API token (hidden, delivered via
  a `0600` fd) and automatically creates/updates the apex A/AAAA records for
  that node's public IPv4/IPv6 (DNS-only, TTL 300). Existing single apex
  records pointing at another host are updated to the node; ambiguous
  conflicts fail closed. Missing public IPv6 is reported explicitly and only
  the A record is created. Each record prints purpose/state/verified status.
- **Regression coverage:** added tests for panel-only DNS (only two panel
  records, panel_only configuration/verification), obfuscated placeholder
  auto-generation, Remote Node DNS flags, and Cloudflare `ReplaceAddressRecord`
  update-vs-conflict behavior.

## Verification summary

- Full `go test ./... -count=1`, `go vet ./...`, frontend typecheck/lint/
  26 Vitest tests/build PASS; `bash -n install.sh` PASS; real nftables helper
  tests PASS.
- Reproducible signed standalone/agent builds from a clean clone of the pushed
  commit matched with `DIFFERENCES=0`; bundle SHA256SUMS/update/release-tool
  verification and public GitHub download verification PASS.

## Assets

- `h2mp-1.0.0-m15.2-linux-amd64.tar.gz` — standalone/control-plane bundle
- `h2mp-agent-1.0.0-m15.2-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit)
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m15.1 Release Candidate Notes - Firewall Reconcile Task-ID & Resume Fix

## Release identifier and status

- **Version:** `1.0.0-m15.1`
- **Channel:** `standalone` (`h2mp-1.0.0-m15.1-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m15.1-linux-amd64`), Linux `amd64`.
- **Schema:** 17 (unchanged from `1.0.0-m15`).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m15.1`). Supersedes `1.0.0-m15`.
- **Baseline:** preserves all `1.0.0-m15` and earlier features and the pinned
  Hysteria 2 Core `v2.14.1`.

## What changed in 1.0.0-m15.1

- **Fix Stage 3b wizard failure (`firewall apply did not succeed: no operation
  id`):** `POST /api/v1/firewall/reconcile` returns its queued task in the
  `domain.OperationTask` JSON shape (`task.id`), while the wizard decoded only
  `operation_id` and therefore aborted even though DNS, certificates and HTTPS
  had already succeeded. The wizard now accepts both `task.id` and
  `operation_id` and waits on the real operation. The Web Onboarding UI has the
  same dual-field fix.
- **Warn and continue on firewall problems:** firewall reconciliation errors,
  conflicts, or unconfirmed applies now print an explicit warning with recovery
  guidance and let the wizard finish so the already-live panel is usable. The
  panel's per-port report still reports every status honestly (provider layer
  remains `BLOCKED/NOT VERIFIED`); the operator can retry reconciliation from
  Infrastructure -> Firewall.
- **Resume panel hostname fix:** when a resumed wizard run skips Stage 3 and
  prints no `panel hostname:` line, `install.sh` now reads the panel hostname
  from `/var/lib/h2mp/wizard-state.json` instead of falling back to the apex
  domain.
- Reminder for installations that failed at Stage 3b under `1.0.0-m15`: the
  1.0.0-m15 wizard state already records `tls` complete, so rerunning the
  `1.0.0-m15.1` installer completes cleanly and the running panel is kept; if
  the firewall task did not apply, run Reconcile from Infrastructure ->
  Firewall or POST `/api/v1/firewall/reconcile`.

## Verification summary

- Added `TestFirewallReconcileTaskIDSupportsDomainTaskShape` for both task JSON
  shapes; existing onboarding/firewall API tests PASS.
- Full `go test ./... -count=1`, `go vet ./...`, frontend typecheck/lint/
  26 Vitest tests/build PASS.
- Reproducible signed standalone/agent builds from a clean clone of the pushed
  commit matched with `DIFFERENCES=0`; bundle SHA256SUMS/update/release-tool
  verification and public GitHub download verification PASS.

## Assets

- `h2mp-1.0.0-m15.1-linux-amd64.tar.gz` — standalone/control-plane bundle
- `h2mp-agent-1.0.0-m15.1-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit)
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m15 Release Candidate Notes - Complete Installer & First-Run Automation

## Release identifier and status

- **Version:** `1.0.0-m15`
- **Channel:** `standalone` (`h2mp-1.0.0-m15-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m15-linux-amd64`), Linux `amd64`.
- **Schema:** 17 (`0017_panel_subdomain_firewall_verification`, SQLite +
  PostgreSQL).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m15`). It is not a production-signed GA release.
- **Baseline:** preserves all `1.0.0-m14.2` and earlier features; pinned
  Hysteria 2 Core remains `v2.14.1` (commit
  `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
  `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`).

## What changed in 1.0.0-m15

- **Installer two-input domain flow / three profiles:** `install.sh` and
  `h2mp-wizard` show Standalone, Control Plane only and Remote Node;
  `all-in-one` is retained only as a legacy alias for Standalone without
  silently rewriting stored deployment records. Panel profiles ask for the
  configuration/apex domain and optional panel subdomain (any valid lowercase
  subdomain, generated 5-char default) plus the Cloudflare token delivered via
  a `0600` fd; Remote Node asks no panel domain and enrolls with CP URL/token.
- **Automatic four-record DNS:** idempotent apex A/AAAA (DNS-only) and panel
  A/AAAA (TTL 300, optional proxy after explicit Full-strict acknowledgement)
  creation/verification with per-record purpose and verified status; missing
  public IPv6 is explicitly reported (`NOT CREATED`), conflicts fail closed.
  Arbitrary panel subdomains supported (schema 17 migration relaxes the legacy
  5-char constraint; existing rows preserved).
- **Per-port firewall reconciliation/verification:** managed groups
  (`wizard-web`, `interface`, `hopping`) are derived from the actual generated
  config and applied through the responsible Agent; unrelated desired rules
  are preserved; conflicts are detected fail-closed; boot restore is verified;
  live `inet h2mp` rules are parsed into `verified_rules`; every required port
  is reported individually with `local_rule`, `local_listener`,
  `provider_firewall=blocked`, and `overall`. A created local rule is never
  treated as proof of provider/external reachability. Remote nodes apply/verify
  on their own Agent; Control Plane-only reports local firewall `BLOCKED`.
- **Full first-run Interface wizard:** collects listen address/port, SNI Guard
  (`strict|dns-san|disable`), SANs, client CA, ECH (enable/public name/config
  ID/max name length/AEADs/key PEM with automatic key generation, public
  ECHConfigList distribution and key rotation), auth (`http`, static password,
  userpass), QUIC obfs (`none|salamander|gecko` with password and Gecko
  min/max packet sizes), congestion (`bbr|reno`, BBR profile
  `conservative|standard|aggressive`), directional bandwidth limits, Brutal
  loss compensation, ignore-client-bandwidth, traffic stats port and hopping
  port set/interval. Empty secrets are generated with documented semantics.
- **Automatic dependency wiring:** ECH public name included in certificate
  SANs/validation and ECHConfigList exposed publicly/redacted private key;
  hopping profile create/apply + all firewall layers + per-port report;
  subscriptions derive compatible settings from the authoritative Interface
  (ECH/obfs/Gecko bounds/BBR/Reno/directional Brutal/hopping/pin) across URI,
  Clash, sing-box, JSON, Xray, sing-box-full and Mihomo with explicit variant
  counts/exclusions. Server bandwidth is reversed to client direction
  (server upload = client download; server download = client upload); no
  Brutal variants when `ignoreClientBandwidth=true`.

## Verification summary

- Full Go test suite, `go vet`, frontend typecheck/lint/Vitest/build PASS.
- Real pinned Core handshake matrix PASS: ECH+Salamander+BBR aggressive,
  Gecko+Reno, directional Brutal, ignoreClientBandwidth+Bbr fallback, and
  fail-closed wrong ECH/SNI/obfs cases.
- Real nftables (unprivileged user+net namespace) PASS: apply/observe
  `verified_rules`, unrelated tables preserved, snapshot rollback, automatic
  desired-table restore after simulated reboot, idempotent re-apply.
- Isolated-netns real pinned Core Port Hopping E2E PASS (Helper redirect +
  official client, pre/post-hop echo, rollback).
- API integration tests PASS: four purposeful DNS records, explicit panel
  subdomain, per-port report/conflict/responsible-node ownership, full
  Interface/dependencies/subscriptions/ECH rotation/ignore-bandwidth, multi-
  Interface config change/idempotent reconcile/hopping disable/failed-apply
  recovery.
- Boundary: no VPS/network provider firewall API is integrated (provider layer
  and external reachability remain `BLOCKED/NOT VERIFIED`); fresh live
  multi-mode VPS run and real public-IPv6 AAAA creation were not performed in
  this campaign. See `research/installer-and-onboarding-automation-report.md`.

## Assets

- `h2mp-1.0.0-m15-linux-amd64.tar.gz` — standalone/control-plane bundle
  (legacy `all-in-one` host install is identical to standalone).
- `h2mp-agent-1.0.0-m15-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit).
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m14.2 Release Candidate Notes - Accounting Target Refresh Fix

## Release identifier and status

- **Version:** `1.0.0-m14.2`
- **Channel:** `standalone` (`h2mp-1.0.0-m14.2-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m14.2-linux-amd64`), Linux `amd64`.
- **Schema:** 16 (no schema change from `1.0.0-m14.1`).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m14.2`). It is not a production-signed GA release.
- **Baseline:** preserves all `1.0.0-m14.1` and earlier features.

## What changed in 1.0.0-m14.2

- **Fix post-config-apply subscription outage:** applying a new Core config
  revision rotates the instance's loopback stats secret. The Agent could poll
  with the previous cached accounting target secret for several seconds,
  receive `stats_unauthorized` three times, and record an explicit
  `stats_unavailable` accounting gap. Because subscription/auth delivery fails
  closed on open gaps, all public subscription URLs then returned generic 404
  (`subscription not available`) until the gap was reconciled with evidence.
- **Agent self-heal:** on a `stats_unauthorized` stats poll the Agent now forces
  an immediate accounting-targets refresh (instead of waiting for the periodic
  15 s refresh) before failures accumulate into a gap. If the new secret is
  valid, the next poll succeeds with no gap; if CP is unreachable or the secret
  truly remains invalid, normal failure accounting still records a gap.
- **Existing installations:** open `stats_unavailable` gaps created before this
  release still require evidence-based reconciliation in
  `Infrastructure → Reconciliation`; this release does not silently close
  existing accounting gaps.

## Verification summary

- Added regression test
  `TestAccountingUnauthorizedRefreshesTargetsWithoutGap` plus existing
  accounting manager WAL/outage/gap tests PASS.
- `go test -count=1 ./internal/agent ./internal/core ./internal/app ./internal/api` PASS.
- Reproducible signed builds and release artifact verification PASS (see
  release assets and `research/m14-post-deployment-remediation-report.md`).

## Assets

- `h2mp-1.0.0-m14.2-linux-amd64.tar.gz` — standalone/control-plane/all-in-one
  bundle.
- `h2mp-agent-1.0.0-m14.2-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit).
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m14.1 Release Candidate Notes - Post-Deployment Remediation

## Release identifier and status

- **Version:** `1.0.0-m14.1`
- **Channel:** `standalone` (`h2mp-1.0.0-m14.1-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m14.1-linux-amd64`), Linux `amd64`.
- **Schema:** 16 (`0016_hopping_port_sets`, SQLite + PostgreSQL).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m14.1`). It is not a production-signed GA release.
- **Signing:** signed with the existing disposable campaign Ed25519 key outside
  the repository; the production ceremony remains owner-controlled.
- **Baseline:** preserves all `1.0.0-m14` and earlier features.

## What changed in 1.0.0-m14.1

- **Arbitrary UDP Port Sets and Port Hopping:** Port Set parser/normalizer,
  multi-range allocations and redirects, subscription renderers/UI, schema 16
  migration in SQLite and PostgreSQL, and loopback-safe redirects using
  `iifname != "lo"`.
- **Firewall boot persistence:** helper persists desired firewall state and
  restores `inet h2mp` on startup/reboot.
- **Xray/Mihomo compatibility fixes:** Xray FinalMask order (`salamander` then
  `udphop`) and direct DNS bootstrap (`localhost`); Mihomo system bootstrap DNS
  (`proxy-server-nameserver: [system://]`).
- **Live concurrency-limit fix:** helper no longer retags the shared
  `/run/h2mp` directory to `h2mp-agent`; added `--socket-dir-group` support and
  ordered helper after `h2mp-server`. This restores authd access to
  `/run/h2mp/authd.sock` so limited subscriptions use live CP reservation
  decisions instead of offline fail-closed denial.
- **Startup metadata sync:** server synchronizes persisted installation
  schema/version metadata on startup.

## Verification summary

- Go vet, full Go tests (including PostgreSQL 16 runtime tests), targeted race
  tests, frontend typecheck/lint/Vitest/build, and reproducible release builds
  passed.
- Live VPS validation passed for schema 16 migration, 17/18 automated ports
  (port 53 automated path `FAIL`; owner-manual evidence reports all ports
  working and 53 remains in the final Port Set), Port Hopping, Brutal, all 9
  subscription formats, real Xray/sing-box/Mihomo data-plane clients, limit 1
  abrupt-interruption lease lifecycle, limit 2 cross-Interface enforcement,
  full VPS reboot with firewall restore, and isolated backup restore.
- Live backup cutover remains **BLOCKED** pending an explicitly approved
  maintenance window; owner GUI client acceptance remains owner-run.
  See `research/m14-post-deployment-remediation-report.md`.

## Assets

- `h2mp-1.0.0-m14.1-linux-amd64.tar.gz` — standalone/control-plane/all-in-one
  bundle.
- `h2mp-agent-1.0.0-m14.1-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit).
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m14 Release Candidate Notes - Domain Separation, Live Accounting & Connection Limits

## Release identifier and status

- **Version:** `1.0.0-m14`
- **Channel:** `standalone` (`h2mp-1.0.0-m14-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m14-linux-amd64`), Linux `amd64`.
- **Schema:** 15 (`0015_domain_accounting_limits`, SQLite + PostgreSQL).
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m14`). It is not a production-signed GA release.
- **Signing:** signed with the disposable campaign Ed25519 key outside the
  repository (public key in `public.key`; production ceremony remains
  owner-controlled, see `release-ceremony.md`).
- **Baseline:** preserves all `1.0.0-m13.x` features including Cartesian
  Hysteria2 variants, ECH server/client support, native client subscriptions,
  usage reporting, quotas, upgrades/backups and pinned Hysteria Core v2.14.1.

## What changed in 1.0.0-m14

- **Separated Panel domain from Hysteria2 apex domain:**
  - migration `0015_domain_accounting_limits` adds per-tenant
    `tenant_domain_mappings` with a cryptographically random 5-character
    lowercase panel label and unique apex/panel hostnames;
  - collision-checked label allocation/regeneration (database + Cloudflare DNS
    any-record check), manual label support, idempotent A/AAAA upserts,
    optional public DNS verification, and **separate** DNS-01 ACME
    certificates for panel and apex with fail-closed validation;
  - atomic mapping commit plus migration of existing enabled Hysteria
    instances to apex SAN/certificate revisions with queued apply tasks;
  - all Hysteria2 subscription/config rendering uses the apex domain as
    canonical server/SNI (including access-profile template overrides) and
    fails closed until the selected certificate covers the apex; existing
    subscription records/tokens are preserved; legacy installations without a
    mapping keep previous behavior;
  - new APIs `GET/PUT /api/v1/domains/configuration`,
    `POST /api/v1/domains/panel-label/regenerate`,
    `GET /api/v1/domains/verification`; Web Panel Settings domain card; wizard
    `--apex-domain` / `--panel-label` with post-TLS HTTPS/redirect/subscription
    route checks.
- **Authoritative real-time Interface/global monitoring and traffic
  accounting:**
  - migration adds `connection_reservations`; live views compute from fresh
    Core `/online` observations plus accepted usage events/buckets from the
    Agent durable WAL;
  - new `GET /api/v1/monitoring/live` and `GET /api/v1/instances/{id}/live`
    return per-Interface connected users/sessions/per-user and Interface
    upload/download totals, rates and 24h hourly history; global view
    deduplicates connected users, sums active sessions/totals/rates and
    aggregates per-user with per-Interface breakdown;
  - stale (>30s default) or future-skewed online evidence is reported
    explicitly with zero live session counts rather than fabricated data;
    out-of-order snapshots are ignored; duplicate usage replay is idempotent;
    disconnect/zero-observation/Core restart clear live sessions while
    preserving traffic history;
  - Monitoring page adds live KPIs/tables with 5-second auto-refresh.
- **Per-Subscription concurrent connection limits:**
  - `subscriptions.max_concurrent_connections` (0 = explicitly unlimited;
    positive 1..100000) editable via API/UI, independent per Subscription and
    shared across all linked Interfaces;
  - atomic slot reservation/reconciliation in the live CP/Authd authentication
    callback (`DecideClientAuthWithDecision` under per-user lock) with lease
    expiry, idempotent decision IDs, no slot creation for failed auth/quota
    denials, and release on disconnect/online zero/timeout/revocation/
    subscription expiry/unlimited update;
  - authoritative `/online` reconciliation re-creates observed slots after
    stale/restart recovery to prevent cap bypass; periodic sweep releases
    timed-out/revoked/expired/unlimited slots;
  - limited subscriptions **fail closed offline** with
    `connection_limit_authority_unavailable` because exact cross-Interface
    atomicity requires live CP; unlimited subscriptions keep prior offline
    snapshot behavior;
  - closed rejection reason `connection_limit_reached` and non-secret audit
    metadata; new `GET /api/v1/subscriptions/{id}/connections`; Web Panel
    create/edit limit and active connection slots view.
- **Post-M13 audit remediation included:** master-key rotation completeness
  (remote backup keys list-all + bounded fail-closed guards), panel TLS
  renewal/reload hygiene, validation/regression fixes and additional tests.

## Verification summary

- `go vet ./...` **PASS**; `go test -count=1 ./...` **PASS**;
  `go test -race -count=1 ./internal/app ./internal/api ./internal/authd
  ./internal/store/sqlite ./internal/agent` **PASS**.
- Real pinned Hysteria Core v2.14.1 integration
  `TestM14RealCoreTelemetryLimitsAndLiveMonitoring` **PASS** (auth callback →
  atomic connection limit, live monitoring/rates/history, second-device denial,
  disconnect release/reconnect, Core restart recovery).
- SQLite migration/upgrade test and SQLite/PostgreSQL migration parity/checksum
  tests **PASS**. **PostgreSQL runtime tests BLOCKED** in this environment (no
  `initdb`/`pg_ctl`/`postgres` server binary; `H2MP_TEST_POSTGRES_DSN` unset).
- Frontend typecheck, lint, Vitest (7 files / 26 tests) and production build
  **PASS**; embedded `internal/web/dist` rebuilt.
- **NOT VERIFIED:** live public Cloudflare/Let's Encrypt production/staging
  DNS/TLS/redirect acceptance, live VPS upgrade/deploy, browser Playwright
  visual acceptance, abrupt silent network-drop release against real Core
  (unit timeout/lease coverage only; Core idle timeout + lease TTL bound it).
  See `research/domain-accounting-connection-limits-implementation-report.md`.

## Assets

- `h2mp-1.0.0-m14-linux-amd64.tar.gz` — standalone/control-plane/all-in-one
  bundle.
- `h2mp-agent-1.0.0-m14-linux-amd64.tar.gz` — remote node bundle (no
  `h2mp-server` binary/unit).
- `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`,
  per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/
  `BUILD-INFO.txt`, and `release-assets.sha256`.

---

# H2MP 1.0.0-m13.8 Release Candidate Notes - Subscription Link Visibility Fix

## Release identifier and status

- **Version:** `1.0.0-m13.8`
- **Channel:** `standalone` (`h2mp-1.0.0-m13.8-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m13.8-linux-amd64`), Linux `amd64`.
- **Schema:** 14.
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m13.8`). It is not a production-signed GA release.
- **Signing:** signed with a disposable campaign Ed25519 key outside the
  repository. The production signing-key ceremony and out-of-band trust-root
  distribution remain owner-controlled steps (`release-ceremony.md`).
- **Baseline:** builds on `1.0.0-m13.5` and adds complete native client
  subscription formats, complete server/client Hysteria obfuscation,
  congestion/BBR-profile and bandwidth support, Web Panel management for
  signed Agent updates, notification channels and remote node backups, and
  reliability/security fixes from the independent acceptance campaign.
  Published tags before this release remain unchanged.

## What changed in 1.0.0-m13.8 (persistent subscription links, usage reporting, creation quotas and live node traffic)

- **Subscription links are always available in the Web Panel:** migration `0014_subscription_token_ciphertext` adds an encrypted `token_ciphertext` column. Create and rotate now store the full subscription token envelope-encrypted under the master key with record-bound AAD; `GET /api/v1/subscriptions/{id}` and list return persistent `url_path`/`url_paths` for authenticated administrators, and the subscription detail page shows copyable default, Xray, sing-box-full and Mihomo URLs at all times.
- **Subscription usage reporting for clients:** every subscription render response (public default/format, authenticated preview, including `304 Not Modified`) now sends the standard `Subscription-Userinfo: upload=…; download=…; total=…; expire=…` header so Hysteria, Clash/Mihomo, sing-box and Xray clients show consumed volume, remaining quota and expiry. A public `GET /sub/v1/{token}/usage` endpoint returns the same report as JSON (subject to the same active/eligibility/gap/quota fail-closed gates), `GET /api/v1/subscriptions/{id}/usage` exposes it to administrators, and the subscription detail page shows a persistent usage card plus copyable usage endpoint.
- **Traffic limits at user creation:** `POST /api/v1/users` accepts `quotas` (daily/weekly/monthly/total) or the convenience fields `traffic_limit_bytes`, `quota_period`, `quota_action` and `quota_reset_anchor`; quotas are created atomically in the user-creation transaction (requiring `quota:write`, audited as `quota.created`, and rolled back with the user on validation errors). The Web Panel create-user dialog now includes an optional traffic limit (GiB), period and enforcement action, and the legacy update/forecast UI remains available.
- **Live node traffic information:** new `GET /api/v1/servers/{id}/live` (`server:read`, `Cache-Control: no-store`) aggregates fresh `online_sessions` per node (counts only observations within the configured freshness window and flags stale evidence) with per-user accepted traffic from the last 60 seconds, returning connected-user count, connected connections, per-user upload/download rates, totals and involved instances. `Infrastructure -> Servers & agents` shows connected users and total upload/download per node with 5-second auto-refresh plus a **Live info** modal listing each user's connections, instances, upload/download speed and total rate.
- **Legacy subscriptions:** existing rows created before migration 0014 keep an empty ciphertext and show a clear warning; one click on **Rotate & show new links** generates and persistently stores fresh links (the old public link stops working immediately). The VPS test subscriptions were rotated once during upgrade acceptance.
- **Security properties preserved:** plaintext token is never stored; `token_hash` and ciphertext are never returned in API responses; public delivery still uses the keyed HMAC lookup and generic redacted 404 fail-closed behavior; master-key rotation rewraps subscription token ciphertexts too.
- **Preserves 1.0.0-m13.7 / m13.6:** migration metadata consistency, native subscriptions, Hysteria feature parity, Web Panel Updates/Notification channels/Node backups, and pinned Hysteria Core v2.14.1.

## What changed in 1.0.0-m13.7 (migration metadata consistency)

- **Installation schema metadata updated on migration/upgrade:** `migrateDatabase`
  now synchronizes the persisted `installation` row (`schema_version` and
  `product_version`) after a successful schema migration, so helper upgrades no
  longer leave the database installation row at the pre-upgrade schema (observed
  as `/api/v1/system/info` reporting schema 12 after upgrading to schema 13 while
  `/api/v1/system/health` correctly reported 13).
- **System info reports live schema:** `GET /api/v1/system/info` now prefers the
  live migrated store schema version and falls back to stored installation
  metadata only if the live lookup fails, keeping Web Panel/API diagnostics
  consistent after upgrades or out-of-band migrations.
- **Regression tests:** upgrade fixture now asserts `installation.schema_version`
  and `product_version` are updated to the migrated/installed release, and a
  service test asserts `SystemInfo` reports the live schema even when stored
  installation metadata is stale.
- **Everything else from 1.0.0-m13.6 preserved:** native subscription formats
  (`xray`, `singbox-full`, `mihomo`) with curated variants, Salamander/Gecko
  obfs and BBR/Brutal bandwidth parity, Web Panel Updates/Notification
  channels/Node backups pages, master-key rotation completeness fix, and pinned
  Hysteria Core v2.14.1.
## What changed in 1.0.0-m13.6

- **Complete native client subscriptions (schema 13, migration `0013_native_subscription_formats`):**
  subscriptions now expose three complete native formats alongside the four
  legacy formats: `/sub/v1/{token}/xray`, `/sub/v1/{token}/singbox-full` and
  `/sub/v1/{token}/mihomo`. Every native config includes curated variants
  (BBR standard/conservative/aggressive, Xray Reno fallback, explicit Brutal
  bandwidth only when the access-profile template provides both rates, and
  port hopping only when an active hopping profile exists), automatic
  selector/url-test/fallback behavior, TLS verification always enabled, and
  self-signed certificate pinning only when required. see
  `docs/subscriptions-and-client-config.md` and
  `../../research/client-subscription-capabilities.md`.
- **Hysteria server/client feature parity:** instance configuration accepts
  Salamander and Gecko obfuscation (Gecko packet bounds), congestion type with
  BBR profile (standard/conservative/aggressive), Brutal bandwidth limits with
  loss compensation control, and `ignoreClientBandwidth`; these are persisted in
  encrypted revisions, rendered into Core YAML, managed from the Web Panel
  config editor, included in diagnostics and all subscription formats, and
  validated by real Xray, sing-box and Mihomo binaries.
- **Web Panel management completeness:** new `Infrastructure -> Updates` page
  for signed Agent update bundle upload (step-up protected) and
  canary/percentage/rest wave plans with target status and abort;
  `Reliability -> Notification channels` page for encrypted webhook channel
  CRUD, test delivery and delivery history; and per-server `Node backups` in
  `Infrastructure -> Servers & agents` for encrypted backup creation, listing
  and typed-confirmation restore through the owning Agent. The capability
  matrix is updated accordingly.
- **Reliability and security audit fixes:** master-key rotation now enumerates
  every remote node backup wrapped key (previously the bounded list request
  could silently return only 50 records) and fails closed when another
  per-tenant secret batch reaches the repository bound instead of rotating
  partially. Subscription delivery remains generic-404 fail-closed on revoked,
  expired, disabled, quota-blocked, gap-blocked or non-recoverable-credential
  states, with no token/secret exposure. No critical defects were found in
  auth/session/TOTP/step-up, tenant scoping, authd callback/control socket,
  Agent mTLS enrollment/rotation/revocation or certificate renewal paths during
  this campaign beyond the rotation completeness fix above.
- **Pinned Hysteria Core unchanged:** v2.14.1, commit
  `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
  `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`.
- **Verification:** full `go vet ./...`, `go test ./... -count=1`,
  `go test -race ./...`, frontend build and Vitest, SQLite/PostgreSQL migration
  and integration tests, real Xray/sing-box/Mihomo config validators, signed
  reproducible builds of both channels, signature/checksum verification, and a
  live test-server backup/upgrade/rollback-readiness and subscription
  acceptance run are recorded in
  `research/h2mp-reliability-client-acceptance-final-report.md`.

# H2MP 1.0.0-m13.5 Release Candidate Notes — Upgrade Health Probe Fix, Salamander Obfs and Web-First Management

## Release identifier and status

- **Version:** `1.0.0-m13.5`
- **Channel:** `standalone` (`h2mp-1.0.0-m13.5-linux-amd64`) and `agent`
  (`h2mp-agent-1.0.0-m13.5-linux-amd64`), Linux `amd64`.
- **Schema:** 12.
- **Status:** campaign-signed release candidate published on GitHub as a
  **pre-release** (`v1.0.0-m13.5`). It is not a production-signed GA release.
- **Signing:** signed with a disposable campaign Ed25519 key outside the
  repository. The production signing-key ceremony and out-of-band trust-root
  distribution remain owner-controlled steps (`release-ceremony.md`).
- **Baseline:** builds on `1.0.0-m13.4` (published pre-release) and adds the
  post-upgrade health-probe fix for wizard-TLS installations below. Published
  tags `v1.0.0-m11`, `v1.0.0-m11.1`, `v1.0.0-m13.3` and `v1.0.0-m13.4` remain
  unchanged.

## What changed in 1.0.0-m13.5 (upgrade health probe for TLS panels)

- **Upgrade health check fixed for wizard-TLS installs:** `h2mp-helper upgrade`
  previously probed only `http://127.0.0.1:8080/healthz` after restarting
  services. On a panel configured by the guided installer (`/etc/h2mp/server-flags.env`
  moves the listener to HTTPS `:443`), the upgrade failed the post-upgrade
  health check and rolled back even though the new panel was healthy.
  `waitHealthy` now reads `H2MP_SERVE_LISTEN` and `H2MP_SERVE_TLS_CERT` from
  `/etc/h2mp/server-flags.env` and also probes the loopback HTTPS listener
  (loopback-only, certificate verification skipped for the local health probe).
  Regression test added (`TestHealthProbesIncludeTLSListenerFromServerFlags`).
- **Preserves 1.0.0-m13.4 changes:** Salamander obfs support (config, Core YAML,
  subscription renderers, Web Panel config editor), wizard firewall-stage
  HTTPS rebase fix, and the 1.0.0-m13.3 web-first management baseline.
- **Verification:** full `go vet ./...`, `go test ./...`, frontend build and
  Vitest; clean reproducible double build of both channels; signature/checksum
  verification; and a signed-bundle upgrade from a wizard-TLS server verified
  post-upgrade panel health, helper doctor, obfs config preservation and a
  direct sing-box tunnel.

## What changed in 1.0.0-m13.4 (obfs support and installer fixes)

- **Hysteria 2 Salamander obfuscation (`obfs`):** instance config input accepts
  `"obfs":{"type":"salamander","password":"..."}` (validated 8–256 characters).
  The rendered Core YAML includes the `obfs`/`salamander` block. The obfs
  password is write-only/redacted in API responses and is preserved when a
  redacted config is saved back from the Web Panel (placeholder resolution).
  Subscription rendering emits obfs in **URI** (`obfs=salamander&obfs-password=…`),
  **Clash** (`obfs`/`obfs-password`), **sing-box** (`obfs.type/password`) and
  **JSON** formats.
- **Web Panel config editor:** adds **QUIC obfuscation (obfs)** (None /
  Salamander) and a Salamander password field; leaving the password empty keeps
  the stored secret. Instance creation help notes the obfs + listen `:443`
  recommendation for ISP/DPI-filtered networks.
- **Wizard firewall-stage fix:** after the TLS stage restarts the panel on its
  HTTPS listener, the wizard now rebases its authenticated API client to
  `https://127.0.0.1:<port>` (preserving session/API key) instead of continuing
  to call the pre-TLS `http://127.0.0.1:8080` address, which caused all
  firewall-rule requests to fail with `connection refused`. Regression test
  added (`TestWizardClientWithBasePreservesSessionOverLoopbackTLS`).
- **Live verification:** on a disposable Linux test server, a real sing-box
  1.14.11 Hysteria 2 client connected directly without a VPN using UDP 443 +
  Salamander obfs, HTTP auth callback, and the Let's Encrypt production panel
  certificate. Subscription public delivery (URI/Clash/sing-box/JSON) included
  obfs, and H2MP-managed `inet h2mp` rules applied/observed successfully.
  Diagnostics passed except the deliberately **unverified** provider-firewall
  check.
- **Tests:** `go vet ./...`, `go test ./...`, 
pm run build`, and Vitest
  25/25 passed; new core/renderer/wizard regression tests cover obfs rendering,
  validation, redaction/placeholder preservation and loopback TLS rebasing.

## What changed in 1.0.0-m13.3 (web-first management and product fixes)

- **Web Panel onboarding (`/onboarding`):** setup wizard verifies from server
  state: trusted panel TLS/DNS, default Hysteria instance creation (HTTP auth
  callback, auto trusted certificate, auto access-profile link), access profile
  management, first client user, subscription generation and connectivity
  diagnostics. Dashboard banner + sidebar entry + command palette.
- **Access profiles in the Web Panel:** new `Access → Access profiles` page
  creates/edits/deletes profiles, links instances, edits client templates and
  formats, sets default. The default profile is created and linked
  automatically when a new instance is created, with a populated template and
  subscription formats.
- **Auth-mode source of truth fixed:** applying a config revision now persists
  the actual auth mode from the active config document; read paths
  (`ListInstances`, `GetInstance`, `GetInstanceStatus`) reconcile stale
  metadata from the active configuration. New-instance UI defaults to HTTP auth
  callback (platform managed); `static_password` is no longer the default path.
- **Automatic trusted-certificate selection:** creating an instance or saving a
  config revision automatically selects the newest valid non-self-signed
  certificate in inventory whose SANs cover all required instance SANs
  (unassigned or assigned to the same instance). Assigned certificates are
  recorded on apply and renewal reassigns them automatically. Manual
  certificate assignment remains available in the Certificates page.
- **Automatic pin management for subscriptions:** self-signed fallback
  instances automatically use the current active certificate fingerprint as
  `pinSHA256` (so pins never go stale after re-apply/renewal); when a trusted
  certificate is active, stale pins are dropped so URI/Clash/sing-box/JSON all
  verify TLS normally.
- **Connectivity diagnostics API/UI:** new
  `GET /api/v1/instances/{id}/diagnostics` and instance-detail diagnostics card
  distinguish active config, local UDP listener/service, auth mode, DNS, TLS
  trust, access-profile linkage, local H2MP-managed `inet h2mp` firewall state,
  and an explicit **unverified** provider/network firewall check. A local
  listener is never claimed to prove external UDP reachability.
- **One-command installer updated:** `install.sh` handles all four profiles,
  verifies the signed manifest with the pinned release public key (no tar hash
  pinning required), configures H2MP local firewall rules for standalone/
  all-in-one, prints the onboarding URL, and documents provider firewall
  limitations. `1.0.0-m13.3` was published as a campaign-signed pre-release.
- **Regression tests:** auto trusted-cert selection, default-profile auto-link,
  auth-mode reconciliation, diagnostics semantics, automatic self-signed pin
  and trusted-cert pin removal; frontend build/typecheck plus existing tests.

## What changed in 1.0.0-m13.2 (guided installer baseline)

- **Guided installer (`h2mp-wizard`) in both signed bundles:** `bin/h2mp-wizard`
  is built, signed, verified and installed to `/usr/local/bin/h2mp-wizard`.
  `h2mp-wizard version` reports the release version; the wizard self-bootstraps
  the verified `h2mp-helper` from the bundle (no manual copy on fresh hosts or
  after purge) and is used for `install` and `enroll --node-side`.
- **Four installation profiles:**
  - `standalone` and `all-in-one`: full stack (panel, local Agent, Hysteria
    core, instance units).
  - `control-plane`: genuine **panel-only** install via helper `--panel-only`
    (owner decision D4 resolved): only `h2mp`, `h2mp-helper`, `h2mp-authd`,
    `h2mp-server`; no `h2mp-agent` binary/config/state/unit, no Hysteria core,
    no `h2mp-instance@.service`. `h2mp-helper doctor` validates the panel-only
    layout (34 checks).
  - Remote Node: agent-only bundle with `enroll --node-side`; the agent bundle
    contains no `h2mp-server` binary or unit.
- **Automatic panel TLS via Cloudflare DNS-01:** the wizard runs a live
  Cloudflare zone/DNS permission preflight before storing the token, stores the
  token encrypted through the panel API, issues the panel certificate through
  Let's Encrypt (DNS-01), writes `/etc/h2mp/panel-tls/` (`0750 root:h2mp`,
  files `0640`) and `/etc/h2mp/server-flags.env`, restarts the server, verifies
  HTTPS + HSTS and the HTTP→HTTPS redirect, and wires the remote Agent gateway
  (`0.0.0.0:8443`, `/var/lib/h2mp/agent-ca`). `--staging` is recommended for
  first validation.
- **Real Cloudflare DNS-01 and A/AAAA automation:** Cloudflare `/dns_records`
  paths fixed; ACME account registration idempotent; DNS-01 propagation checks
  query authoritative nameservers by concrete IPv4 address with an 8s grace
  period; A/AAAA upsert is opt-in, idempotent, conflict-safe (409 on different
  content), rejects private/loopback/link-local IPv4 and offers AAAA only after
  a strict global IPv6 + outbound `tcp6` reachability check. Real Cloudflare
  API and Let's Encrypt **staging** were exercised end-to-end; Let's Encrypt
  production remains **NOT VERIFIED**.
- **Durable resume:** state is persisted atomically after each stage/milestone
  (`install`, `login`, `dns`, `certificate`, `tls`, `firewall`, `report`); a
  rerun skips completed stages, re-authenticates with the rotated password
  without repeating rotation, and allows the panel to keep port 8080 occupied.
  `--upgrade` forces the upgrade path on a completed install.
- **Prerequisites and precedence:** 
ftables` is checked in stage 0 with a
  distro install hint before any mutation; `h2mp-server.service` ExecStart no
  longer hard-codes `--listen`; explicit argv flags win over
  `server-flags.env` (even at default values) and environment variables fill
  unset flags.
- **Fixes:** panel `WriteTimeout` 150s for synchronous ACME issuance;
  `CAP_NET_BIND_SERVICE` for public port 443; panel-TLS file ownership;
  HTTPS-check retry; `enroll --node-side` dispatch; wizard borrowed-fd flake
  fix; FixedClock mock CA tests.
- **Documentation:** installation-first root README, updated standalone/first-run/
  upgrade/backup/troubleshooting/platform/known-limitations/release docs, and
  honest recording of unverified production behavior.

## M13 baseline changes preserved

- **Distribution matrix expansion (amd64):** the Standalone/Agent installer
  accepts Ubuntu 22.04/24.04 LTS, Debian 12+ and RHEL-family 9
  (RHEL/Rocky/Alma/CentOS 9) on Linux amd64 with systemd >= 249; unsupported
  OS/version/architecture fails closed. Verified with signed install, upgrade,
  downgrade refusal, helper/doctor, systemd hardening, nftables preservation,
  real pinned Core/client E2E, purge uninstall and WSL reboot-persistence on
  Ubuntu 24.04, Ubuntu 22.04, Debian 12 and Rocky 9.
- **Retention safety:** backup deletion/expiry fails honestly when archive
  removal or metadata update fails; regression tests cover expired-backup
  cleanup and removal-failure behavior.
- **Reliability/operability:** verified disk-full behavior, storage sizing,
  PostgreSQL backup/restore/PITR, clean-host DR, multi-node outage/reconnect,
  signing/provenance and security regression.
- **Post-audit M13 remediation (schema 12):** external webhook alert channel
  with encrypted signing secret, SSRF/DNS-rebinding/redirect protections,
  retry/backoff/dead-letter, test-send and delivery history; session-bound
  step-up re-authentication for restore/update and designated sensitive
  actions, with TOTP support and CLI/UI support; active default-seeded
  `cert_renew` durable scheduled job; ACME DNS-01 Cloudflare adapter with
  encrypted credentials; chain-safe audit/security retention with tombstones
  and usage/rollup retention; `h2mp-server rotate-key` full-DB envelope rewrap
  with atomic key swap and previous-key escrow; panel HTTP→HTTPS redirect
  listener (`--http-redirect`).
- **Documentation/runbooks:** platform support matrix, upgrade and rollback
  guidance (schema-changing upgrades), key custody/DR, security response,
  storage/retention, known limitations and offline signing ceremony procedures.

## Compatibility and upgrade notes

- Database migrations remain forward-only through schema version 12
  (`0001`–`0012`). Migration `0012_m13_hardening` adds session step-up expiry,
  notification delivery/outbox rows, DNS-provider reference on certificates,
  audit prune tombstones, usage retention baselines and the updated SQLite/PG
  append-only delete guard. Standalone SQLite upgrades from `1.0.0-m11.1`
  (schema 9) to the M13 schema 12 line were exercised end-to-end with data,
  instance, certificate and Core echo preservation.
- **Schema-changing upgrade procedure:** run the helper from the extracted new
  signed bundle (`<bundle>/bin/h2mp-helper upgrade --bundle <bundle>
  --public-key <trusted-release.pub>`), not an older installed helper that
  predates the new migrations. For Control Plane only add `--panel-only`; for a
  Remote Node add `--mode agent` and use the agent bundle. The new helper
  embeds the new migrations and records the resulting schema version in
  `/var/lib/h2mp/install.json`.
- **Prerequisites:** install 
ftables` before installation on a clean host
  (`apt-get install -y nftables` or `dnf install -y nftables`). The wizard and
  helper fail fast with a clear hint if it is missing.
- Release signing in this candidate uses a disposable campaign Ed25519 key
  outside the repository. Production key custody/ceremony remains an
  owner-controlled step (see `release-ceremony.md`); no production key was
  generated, committed or used.

## Supported platform and verification envelope

- **Verified:** Linux amd64 under WSL2 with systemd 255 (Ubuntu 24.04.5),
  systemd 249 (Ubuntu 22.04.5), systemd 252 (Debian 12), and systemd 252
  (Rocky Linux 9.9); nftables 1.0.2/1.0.6/1.0.9; pinned Core v2.14.1;
  PostgreSQL 16.2 isolated clusters for Mode B and backup/PITR drills.
- **Installer acceptance (2026-12-25):** real disposable Ubuntu 24.04 WSL VMs
  with real Cloudflare API and Let's Encrypt **staging**: P1 standalone, P2
  control-plane (panel-only), P3 remote node, P4 all-in-one, mid-run resume,
  nftables preflight and real Cloudflare A/AAAA upsert PASS; full
  `go test ./...`, `go test -race ./...`, `go vet ./...` and bundle signature
  verification PASS. Evidence: `research/installer-remediation-evidence/` and
  `research/installer-implementation-report.md` §7.
- **NOT VERIFIED / not claimed:** arm64, physical/bare-metal hosts, non-WSL
  kernels, independent external hypervisor VMs, Let's Encrypt **production**
  issuance (staging verified), real nftables firewall apply through wizard stage
  3b (runs used `--no-firewall`), automatic AAAA on a host with real public
  IPv6 connectivity (gating unit-tested; Cloudflare AAAA API verified via panel
  API), end-to-end VPN client tunnel handshake, independent third-party
  penetration testing, production signing ceremony. See `known-limitations.md`
  and `platform-support.md`.
- **Scale/performance envelope:** benchmarked on an 8-vCPU WSL2 host for the
  documented moderate personal-use envelope (see
  `research/m13-performance-benchmark-report.md`); results are sequential
  single-client characterizations, not saturation or multi-host guarantees.
- **Retention:** metrics/alert/backup retention plus chain-safe audit/security
  retention and usage/rollup retention are implemented and tested; audit
  tombstones and day rollups preserve verification and quota totals. Retention
  windows remain fixed in `internal/config/retention.go`. Sizing and operational
  guidance are in `storage-and-retention.md`.

## M12 baseline preserved

Centralized Mode B (Agent-only signed deployment, mTLS enrollment/rotation/
revocation, PostgreSQL production profile, remote node backup/restore/update
waves, PostgreSQL logical backup/restore and PITR) remains as verified in M12
and is re-exercised in M13/M13.2 evidence. Published tags `v1.0.0-m11` and
`v1.0.0-m11.1` were not modified.

### 1.0.0-m13.9 release candidate (2026-12-26)
- **Version:** `1.0.0-m13.9` (schema 14; no new migration required)
- **Features:** per-Core Cartesian Hysteria2 client variants for Xray, sing-box and Mihomo (BBR standard/conservative/aggressive, Xray-only Reno, conditional explicit Brutal, active-profile hopping combinations with exact range/interval), stable unique identities, machine-readable exclusions/reasons, correct format-specific TLS pin/CA mapping and fail-closed sing-box/mTLS handling; server-side ECH key generation/import/validation, deterministic YAML `ech.keyPath`, encrypted desired-state/Agent/Helper delivery (`ech-keys.pem` 0600) and server-matched client ECH emission; Web Panel subscription variant diagnostics with Core/format/effective settings/compatibility/experimental/exclusion/exact-representation warnings; deprecated/inert fragment alias labelling for Hysteria2 QUIC/UDP (Gecko remains the only protocol-native experimental QUIC handshake fragmentation option; Starifly/Exclave documented as external TLS-over-TCP-only tools).
- **Channels:** standalone `h2mp-1.0.0-m13.9-linux-amd64` and agent `h2mp-agent-1.0.0-m13.9-linux-amd64`; campaign-signed GitHub pre-release.
