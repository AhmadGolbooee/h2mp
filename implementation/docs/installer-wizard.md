# Guided Installation Wizard (`h2mp-wizard`)

`h2mp-wizard` is the unprivileged guided installer orchestrator delivered by
the installer-automation campaign (`research/installer-automation-spec.md`,
G-2) and included in the `1.0.0-m13.8` release candidate bundles. It drives
**only existing interfaces** — `h2mp-helper` install/upgrade/doctor verbs, the
loopback panel API, and the `h2mp` CLI — and holds no install logic of its own.
It never performs privileged mutation outside the helper verbs, and it never
runs a parallel install engine. The release build stamps the binary's version
with `-X main.version=<release version>`; `h2mp-wizard version` reports the
bundle release version (`1.0.0-m17.2` for the current candidate).

## 1. Commands

```
h2mp-wizard install [flags]   guided install/upgrade on this host
h2mp-wizard enroll [flags]    print CP-side + node-side enrollment steps
h2mp-wizard version
```

Install flags:

| Flag | Meaning |
|---|---|
| `--profile <standalone\|control-plane\|node>` | Installation profile (§2), default `standalone`; legacy `all-in-one` is accepted as an alias for standalone without rewriting the requested label in state/records. |
| `--bundle <dir>` | Signed release bundle directory (required). |
| `--public-key <file>` | Trusted Ed25519 release public key. Never read from the bundle itself. |
| `--url <https://host>` | Panel base URL for API calls (default `http://127.0.0.1:8080`). |
| `--hostname <fqdn>` | Legacy single-domain public panel hostname for DNS+TLS. |
| `--apex-domain <fqdn>` | Configuration/apex domain for Hysteria2 subscriptions; panel uses an explicit or generated subdomain. |
| `--dns-method <cloudflare\|manual>` | DNS configuration method. `cloudflare` uses the Cloudflare token (env/fd/stdin) for records + DNS-01; `manual` needs no Cloudflare account/token, prints required A/AAAA (and panel-only apex `_acme-challenge` TXT) records, verifies propagation and issues certificates via ACME HTTP-01. Prompted when omitted; a supplied Cloudflare token implies `cloudflare` for backward compatibility. |
| `--panel-label <subdomain>` | Optional panel subdomain under the apex (e.g. `panel` or `panel.eu`); empty generates a random 5-character label. |
| `--ipv4 <addr>` / `--ipv6 <addr>` | Public addresses for automatic apex+panel A/AAAA records (otherwise auto-detected; missing IPv6 is reported explicitly). |
| `--panel-proxied` | Proxy the panel subdomain through Cloudflare (requires explicit Full-strict acknowledgement; apex records always stay DNS-only). |
| `--cf-token-env <name>` / `--cf-token-fd <n>` | Cloudflare API token via env/fd (secrets are never accepted in argv; `install.sh` uses a 0600 token file on fd 3). |
| `--cf-base-url <url>` | Override the Cloudflare API endpoint. Loopback test fixtures / air-gapped only. |
| `--staging` | Use the Let's Encrypt staging directory (recommended for the first run). |
| `--email <addr>` | ACME contact email. |
| `--api-key-env <name>` | Env var holding an admin API key — session-less alternative to the password login. |
| `--yes` | Skip the confirmation prompt. |
| `--no-tls` | Skip the DNS+TLS stage (loopback-only installs). |
| `--no-firewall` | Skip the firewall stage. |
| `--state-file <path>` | Resumable wizard state (default `/var/lib/h2mp/wizard-state.json`, non-secret; `H2MP_STATE_DIR` overrides the directory). |
| `--upgrade` | On an existing completed install, force the helper upgrade path instead of verify-only. |

## 2. Installation profiles

| Profile | Helper mode | Local node workload | TLS/DNS stage |
|---|---|---|---|
| P1 `standalone` | `install --mode standalone` | full stack incl. local agent | yes (apex+panel DNS/TLS + local firewall reconcile) |
| P2 `control-plane` | `install --mode standalone --panel-only` (D4 resolved: panel-only) | panel only — **no local Agent binary/service/config, no Hysteria core or instance unit**; remote nodes enroll later | yes (panel/DNS/TLS); local firewall honestly `BLOCKED` on panel-only host, remote node ports reconciled on responsible node |
| P3 `node` | `enroll` (agent-only; `h2mp-helper install --mode agent` on the node); `install --profile node` is intentionally rejected and points to `enroll` | agent + core only | no panel domain/DNS-01 on nodes; enrolls via CP URL + one-time token; asks apex domain + Cloudflare token and creates/updates its own apex A/AAAA records |
| Legacy `all-in-one` | `install --mode standalone` | identical full stack to `standalone` | yes |

The user-facing installer menu shows only the three profiles above.
`all-in-one` is retained solely as a backward-compatible alias (the requested
label is preserved in wizard state and existing deployment records are never
silently rewritten).

> P2 note (owner decision D4, resolved 2026-12-25): `control-plane` is
> genuinely panel-only. The helper `--panel-only` install mode copies only the
> four panel/control binaries (`h2mp`, `h2mp-helper`, `h2mp-authd`,
> `h2mp-server`), omits the Hysteria core, `h2mp-agent` binary, agent
> config/state/runtime directories and the `h2mp-agent.service` /
> `h2mp-instance@.service` units, and records profile `control-plane-only` in
> install metadata. `h2mp-helper doctor` validates the panel-only layout
> (`core_binary`, `agent_binary_absent`, `agent_config_absent`,
> `unit_*.service_absent`). The remote Agent gateway is still exposed by
> `h2mp-server` so P3 nodes can enroll.

## 3. Stage flow (mirrors spec §5)

- **Stage 0 — Preflight:** platform/systemd detection, bundle + trusted public
  key located (the key must come from a separate trusted channel), `nftables`
  prerequisite check (fails fast with the distro install hint, e.g.
  `apt-get install -y nftables`, before any mutation), free disk and port
  probes, plan + explicit confirmation (`--yes` to skip). The signed bundle is
  verified and `bundle/bin/h2mp-helper` is self-bootstrapped to
  `/usr/local/lib/h2mp/h2mp-helper` when missing or different — no manual
  helper copy is needed on a fresh host. When `/var/lib/h2mp/install.json`
  exists the port-8080 check is skipped (the existing panel owns it), allowing
  resume/upgrade runs.
- **Stage 1 — Plan/profile:** profile mapping, existing-install detection via
  `/var/lib/h2mp/install.json` (routes to `upgrade`/verify-only paths; state
  marks install complete; `--upgrade` forces upgrade on a completed install).
- **Stage 2 — Install/upgrade:** `h2mp-helper install`/`upgrade` with the
  profile-appropriate mode (`--panel-only` for `control-plane`); the one-time
  Owner password is relayed only through the secret channel (fd 3) and shown
  once, never logged.
- **Stage 2b — Login:** session login with the one-time password (TOTP
  challenge supported via `/auth/totp/verify`), immediate one-time password
  rotation via `/auth/password/change` (the rotated session cookies are
  adopted), or `--api-key-env` Bearer mode.
- **Stage 3 — DNS + TLS** (`--no-tls` skips; use `--staging` for first
  validation — staging is the verified acceptance path, production Let's
  Encrypt issuance is implemented but NOT VERIFIED):
  0. **Apex/panel mode** (`--apex-domain`): asks/saves only the configuration
     domain and panel subdomain, then calls `PUT /api/v1/domains/configuration`
     with the Cloudflare provider, public IPv4/IPv6 and optional panel proxy
     flag. H2MP idempotently upserts the four address records (apex A/AAAA
     DNS-only, panel A/AAAA TTL 300), verifies resolution, issues/reuses
     separate trusted certificates for apex and panel, stores the separated
     mapping, migrates existing instance configs to the apex SAN/certificate,
     and prints each record with its purpose and verified state. In
     **Control Plane only** mode (`panel_only=true`) only the panel A/AAAA
     records are created here; apex endpoint A/AAAA records are created by the
     Remote Node installer so they point at the responsible node. Missing IPv6
     is reported as `DNS AAAA records: NOT CREATED` with an IPv4-only notice.
     After restart, the firewall stage reconciles panel HTTP/HTTPS and Agent
     gateway rules through `POST /api/v1/firewall/reconcile` and prints each
     required port's `local_rule`, `local_listener`, `provider_firewall` and
     `overall` status (provider firewall is always `BLOCKED/NOT VERIFIED`).
  1. Cloudflare token guidance (minimal scopes) and secure input (legacy
     single-domain mode and apex mode).
  2. **Preflight before store:** live `Zone:Read` + `DNS:Edit` probe
     (`_acme-challenge-wizard.<hostname>` create/delete) composed from the
     existing provider primitives; any failure aborts before any credential is
     stored, and surfaced errors are token-redacted.
  3. Provider store via `POST /api/v1/dns-providers` (encrypted at rest,
     `api_base` mirrors the wizard-side endpoint when overridden).
     Re-runs reuse the `wizard-<hostname>` provider row.
  4. Optional A/AAAA record upsert (opt-in; proxied mode requires an explicit
     `full-strict` acknowledgement — the wizard never changes zone-wide SSL
     settings). IPv4 autodetection rejects private/loopback/link-local
     addresses. AAAA is offered only after a strict IPv6 reachability check:
     a global public IPv6 source address **and** a successful outbound `tcp6`
     dial (Cloudflare/Google DNS on port 443); hosts without IPv6 skip AAAA.
     Real Cloudflare A/AAAA create, idempotent re-run and conflict-409 are
     covered by tests and VM acceptance.
  5. Panel certificate via DNS-01
     (`POST /api/v1/wizard/panel-certificate`); re-runs reuse an existing
     `wizard-panel-<hostname>` certificate via the hostname lookup. The
     DNS-01 propagation poll queries the zone's authoritative nameservers
     directly (concrete IPv4 addresses resolved by the wizard host, with an
     8s grace period and default-resolver fallback) so IPv4-only hosts do not
     dial an unreachable IPv6 NS address and recursive negative caches do not
     poison the wait.
  6. TLS material retrieval (`POST .../tls-material`) written to the dedicated
     panel TLS directory `/etc/h2mp/panel-tls/` (dir `0750 root:h2mp`, cert/key
     `0640 root:h2mp`; the helper-owned `/etc/h2mp/certs` stays `0700
     root:root`), bounded non-secret flags in `/etc/h2mp/server-flags.env`
     (G-1 `EnvironmentFile=` mechanism), service restart via helper-scoped
     systemctl, local (retried up to 30s) + public HTTPS checks incl. HSTS.
     The flags file also wires the remote Agent Gateway:
     `H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443` and
     `H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca`, and stage 3 verifies the
     gateway listener is accepting TCP connections.
  7. Flag precedence: `h2mp-server.service` ExecStart omits `--listen`, so the
     server default (`127.0.0.1:8080`) is used when no env/TLS flags are set.
     `applyServeFlagEnvironment` uses `flag.FlagSet.Visit`, so explicit argv
     flags always win (even when set to the default value), while environment
     variables fill flags not present on the command line.
- **Stage 3b — Firewall:** calls `POST /api/v1/firewall/reconcile` with
  `include_panel=true` and the actual panel HTTP/HTTPS and Agent gateway ports.
  H2MP derives the managed rule groups from the actual generated config,
  detects conflicts, applies through the responsible Agent when available,
  waits via `GET /api/v1/operations/{id}`, and prints each required port from
  `GET /api/v1/firewall/reconciliation` (`local_rule`, `local_listener`,
  `provider_firewall`, `overall`). Local rule creation is never treated as
  proof of provider/external reachability: provider firewall is always reported
  `blocked`/`NOT VERIFIED`. Control Plane-only has no local Agent for the local
  apply path, so local firewall automation is honestly reported `BLOCKED` and
  the operator must open the panel/Agent ports in the provider/host firewall;
  remote node Interface/hopping ports are applied and verified on the
  responsible node.
- **Stage 5 — Report:** `h2mp-helper doctor`, certificate expiry watch
  (`GET /api/v1/wizard/expiring-certificates`), summary report (no secrets).

Re-run/resume semantics: every stage is idempotent; state is persisted
atomically after each stage/milestone (`install`, `login`, `dns`,
`certificate`, `tls`, `firewall`, `report`). A rerun skips completed install
and DNS stages, re-authenticates with the rotated admin password (or
`--api-key-env`) without repeating bootstrap/rotation, allows the panel to
keep port 8080 occupied, and continues TLS wiring. A completed install
rerun defaults to verify/upgrade; `--upgrade` forces the upgrade path.

## 4. Secret handling

- Tokens/passwords enter via env var, file descriptor, or stdin prompt —
  **never** argv — and are never echoed, logged, or persisted.
- `wizard-state.json` stores only IDs, flags and dates (profile, hostname,
  provider/certificate IDs, completed stages). A test walks every stage with
  secrets in play and asserts nothing lands in the file.
- The one-time Owner password is relayed through fd 3 exactly once and
  rotated at first login; after rotation the bootstrap credential is dead.
- Preflight and API errors are passed through `redactToken` before printing.

## 5. Distribution

`h2mp-wizard` is included in **both** signed release bundles (`bin/h2mp-wizard`
in the `standalone` and `agent` channels; `release.RequiredBundleBinaries` and
`scripts/release-build.{sh,ps1}` enforce it) and installs to
`/usr/local/bin/h2mp-wizard` on standalone/control-plane hosts (legacy
`all-in-one` is treated as standalone).
It has no service unit.

Self-bootstrap: `install` and `enroll --node-side` verify the signed bundle
(`install.VerifyBundle` / `VerifyAgentBundle`) and install
`bundle/bin/h2mp-helper` to `/usr/local/lib/h2mp/h2mp-helper` when it is
missing or differs from the verified artifact. Fresh hosts and
`uninstall --purge` hosts therefore need no manual helper copy. The helper is
then used for the profile install verb and all later `doctor`/`status` calls.

`enroll` (CP side) creates the remote server entry + one-time enrollment
token; `enroll --node-side` maps its flags onto
`h2mp-helper install --mode agent` after self-bootstrapping the helper, then
(optionally, when `--apex-domain` is supplied by `install.sh`) creates/updates
the apex A/AAAA endpoint records with the Cloudflare token supplied via
`--cf-token-fd`/`--cf-token-env` and verifies resolution. On the
CP, stage 3 wires the remote Agent Gateway (`H2MP_SERVE_AGENT_LISTEN` /
`H2MP_SERVE_AGENT_CA_DIR`), verifies the listener, and the firewall stage
opens TCP 8443, so P3 needs no manual flags-file edits. `/var/lib/h2mp/agent-ca`
is allowed by the helper's `checkNoForeignFiles` upgrade check.

## 5.1 Web Panel onboarding after install

After the wizard finishes, open `https://<panel-hostname>/` and use **Setup
wizard** (`/onboarding`, also linked from the Dashboard). Both the Setup
wizard and the Instances Create modal include a **Server** selector (local or
enrolled Remote Node) so Control Plane-only panels target the responsible
node without any CLI step. The wizard verifies panel
TLS/DNS, collects the full Interface configuration (SNI guard, SANs, ECH
enable/key/public name/config list/rotation, auth, Salamander/Gecko obfs,
BBR/Reno/profiles, directional bandwidth, Brutal loss compensation,
ignore-client-bandwidth, hopping port set/interval, traffic stats port),
automatically links the default access profile, creates/applies hopping when
enabled, reconciles and reports every firewall port, walks through the first
client user and subscription, and shows live connectivity/dependency
diagnostics. Routine instance/TLS/profile/user/subscription/firewall/backup
operations are available in the Web Panel; see
`web-panel-capability-matrix.md` and
`research/installer-and-onboarding-automation-report.md`.

`install.sh` runs the wizard unattended after asking for the profile and
profile-specific values (apex domain + optional panel subdomain for panel
profiles; CP URL/token for Remote Node without any panel domain), configures
H2MP-managed local rules through reconciliation for standalone, and explicitly
reminds the operator that VPS provider/network firewall rules (including
instance UDP/hopping ports) cannot be verified or changed from inside the
server.

## 6. Verification status

- Real-VM acceptance (`1.0.0-m13.3` baseline, 2026-12-25 remediation run,
  disposable WSL Ubuntu 24.04 VMs imported from a clean debootstrap rootfs,
  real Cloudflare API + Let's Encrypt **staging**): **P1, P2, P3, P4 PASS
  end-to-end** through `h2mp-wizard`.
  - P1 standalone: self-bootstrap from signed bundle (no manual helper copy),
    real CF preflight + A record upsert, LE staging DNS-01 certificate, TLS +
    HSTS + 308 redirect, gateway listener on `0.0.0.0:8443`, `doctor` 35/35
    PASS, 4 services active.
  - P2 `control-plane`: panel-only assertions verified — no `h2mp-agent`
    binary/unit/config/state, no Hysteria core binary, no
    `h2mp-instance@.service`; `doctor` 34 PASS (including the panel-only
    `*_absent` checks); gateway listening; TLS/HSTS/redirect OK.
  - P4 `all-in-one`: TLS + `doctor` 35/35 PASS; instance config applied and
    started; `h2mp-instance@<name>.service` active+enabled, real `hysteria`
    process listening UDP `:24443` + stats TCP `127.0.0.1:29031`.
  - P3 remote node: CP-side `enroll` + node-side `enroll --node-side` with
    wizard self-bootstrap from the agent bundle (no manual helper copy); agent
    `online` on CP (`/servers/{id}/health` + `/agent`), gateway requests 200,
    `doctor --mode agent` PASS, re-enroll 409, revoke 200 → status `revoked`
    and gateway 403 denials, new token after revoke 409.
  - Mid-run resume: killed immediately after the `dns` stage state was saved
    (state had `install,login,dns`, panel still occupied `127.0.0.1:8080`);
    rerun with no Cloudflare token env skipped install/login/DNS, prompted the
    rotated admin password, issued the certificate, wired TLS, and finished
    with all stages recorded and `doctor` 35/35 PASS.
  - Real Cloudflare A/AAAA upsert via the panel API: A create verified in CF;
    AAAA create 200 (created=true), idempotent repeat 200 (found_existing,
    created=false), conflicting AAAA 409; test records deleted afterwards.
  - `nftables` preflight: fresh host without `nft` aborts at stage 0 with the
    install hint (exit 1, no mutation); after `apt-get install -y nftables`
    install succeeds.
  - Flag precedence: explicit argv wins over `server-flags.env` (including
    when explicitly set to the default), env fills only unset flags; unit
    ExecStart no longer hard-codes `--listen`.
- Automated verification: `go vet ./...`, `go test ./...`,
  `go test -race ./...` exit 0; both signed bundles pass `release-tool verify`;
  `cmd/h2mp-wizard` `-count=15` run passes without the former
  connection-refused flake (root cause was a borrowed file descriptor closed
  by `readSecretFD` while an `os.File` finalizer later closed a reused fd;
  fixed with the `borrowedSecretFiles` pattern).
- Wizard API endpoints, DNS-01 issuance, TLS material, expiry watch, A/AAAA
  upsert and preflight are covered by `internal/api/wizard_endpoints_test.go`
  and `cmd/h2mp-wizard/{wizard,acceptance}_test.go` against in-process mock
  Cloudflare + ACME CA fixtures.
- `1.0.0-m17.2` validates the ACME contact email as ASCII-only before account
  registration/issuance and heals the reserved `wizard` ACME account contact
  email when the installer is resumed with a valid address.
- `1.0.0-m17.1` fixes the website parent directory permissions
  (`/usr/local/share/h2mp` was created 0700 root:root under the installer's
  umask 077, blocking the `h2mp` server user; now 0755 root:root on install and
  rollback restore).
- `1.0.0-m17` makes Cloudflare optional with a prompted DNS configuration
  method: Cloudflare API (existing automatic records + DNS-01) or Manual DNS
  (print all required records with type/name/value/TTL/proxy/purpose, wait for
  propagation verification, no Cloudflare token; certificates use ACME HTTP-01,
  with a manual `_acme-challenge` TXT DNS-01 flow for the Control Plane-only
  apex certificate). HTTP-01 renewals are served by the port-80 redirect
  listener. Remote Node manual apex DNS follows the same choice and
  propagation verification. `--dns-method` defaults to Cloudflare when a
  token env/fd is supplied, preserving existing scripts.
- `1.0.0-m16` adds the Cloud Panah static website served on the apex domain by
  `h2mp-server` (SNI cert selection + Host routing; panel stays on its separate
  subdomain). The installer copies `website/cloud-panah/*` to
  `/usr/local/share/h2mp/cloud-panah`, and in apex mode the wizard writes the
  apex certificate/key to `/etc/h2mp/panel-tls/website.{crt,key}`, adds the
  `H2MP_SERVE_WEBSITE_*` flags to `/etc/h2mp/server-flags.env`, and runs a
  local loopback HTTPS `/healthz` check with the website Host header.
- `1.0.0-m15` adds the apex/panel two-input domain flow, four-record DNS
  purpose/verification, per-port firewall reconciliation/verification report,
  full first-run Interface/onboarding wizard with automatic ECH/obfs/BBR/Reno/
  Brutal/hopping dependency linking, subscription derivation with variant
  counts/exclusions, legacy `all-in-one` compatibility, and schema 17 migration.
  Real pinned-Core handshake matrix (ECH, Salamander, Gecko, BBR, Reno,
  directional Brutal, negative fail-closed cases), real nftables apply/observe/
  reboot-restore/rollback, and isolated-netns real Core Port Hopping E2E pass
  locally; provider firewall API and a fresh live multi-mode VPS run remain
  explicit limitations (see the installer automation report).
- `1.0.0-m13.8` adds the stage-3b fix (the wizard rebases its authenticated
  API client to `https://127.0.0.1:<port>` after the TLS restart instead of
  calling the pre-TLS `:8080` address) with a regression test. On a live
  disposable test server, the wizard-installed panel issued a Let's Encrypt
  **production** certificate, H2MP-managed `inet h2mp` rules applied/observed,
  and a real sing-box 1.14.11 Hysteria 2 client connected directly without a
  VPN using UDP 443 + Salamander obfs. A clean-VM wizard run through stage 3b
  with the fix, automatic AAAA on real public IPv6, and Clash/Mihomo/mobile
  client handshakes remain **NOT VERIFIED**.
- The node-side enrollment flow reuses the M12 agent enrollment path
  (`internal/install/agent.go`); the wizard's `enroll` command prints the
  exact CP/node commands.

Remaining limitations: none of the previous remediation blockers remain open.
Environment note: the Cloudflare zone `deltakronecker.dpdns.org` stopped
propagating new records during acceptance, so `delta-kronecker.kdns.fr` was
used; this is not a product issue.
