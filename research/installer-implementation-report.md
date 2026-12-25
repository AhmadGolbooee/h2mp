# Installer Automation — Implementation Report (M12 campaign)

Implementation of `research/installer-automation-spec.md`: the `h2mp-wizard`
guided installer, the supporting bounded extensions (G-1 TLS wiring, G-3/4 DNS
record automation, G-5 expiry watch, wizard API surface), docs, and tests.
Every claim below is backed by code that builds, `go vet`-clean, and tests
that were actually executed in this workspace (WSL Ubuntu 24.04, Go at
`/opt/go/bin/go`). Public-internet items are explicitly marked **NOT
VERIFIED**.

---

## 1. Delivered scope

### 1.1 `cmd/h2mp-wizard` (G-2) — unprivileged orchestrator
- Commands: `install`, `enroll`, `version`; version is stamped at release
  build time with `-X main.version=<release version>` (`1.0.0-m13.2` for the
  release-preparation candidate; development builds report `dev`).
  Shipped in `bin/h2mp-wizard` in both the standalone and agent signed
  bundles and installed to `/usr/local/bin/h2mp-wizard`; not a runtime service.
- Stages (spec §5): 0 preflight (platform/systemd/bundle/key/nftables/disk/
  ports, signed-bundle helper self-bootstrap, plan + confirm) → 1 profile/plan
  (existing-install detection via `/var/lib/h2mp/install.json`; `--upgrade`
  forces upgrade on a completed install) → 2 helper install/upgrade with
  one-time password relay over fd 3 → 2b login (password, TOTP challenge via
  `/auth/totp/verify`, immediate one-time password rotation via
  `/auth/password/change`, or `--api-key-env` Bearer mode) → 3 DNS+TLS →
  3b firewall → 5 doctor + expiry watch + report.
- Profiles: P1 `standalone`, P2 `control-plane` (genuinely panel-only via
  helper `--panel-only`; D4 resolved), P3 `node` (agent-only via `enroll`,
  self-bootstrapping the helper from the agent bundle), P4 `all-in-one`. No
  parallel install engine: all host mutation goes through `h2mp-helper` verbs;
  all panel state through the loopback API.
- Resumable non-secret state (`wizard-state.json`, atomic 0600 write,
  `H2MP_STATE_DIR` override), persisted after every stage/milestone
  (`install`, `login`, `dns`, `certificate`, `tls`, `firewall`, `report`).
  Resume skips done stages, re-authenticates with the rotated admin password
  (no repeated rotation), and allows port 8080 to remain occupied when
  `install.json` exists. Secrets never persisted, never in argv, token-redacted
  error paths.
- Stage 3 wires the remote Agent Gateway (`H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443`,
  `H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca`), verifies the TCP listener,
  and the firewall stage opens 80/443/8443.
- IPv4/IPv6 gating: `publicIPv4` rejects private/loopback/link-local;
  `detectPublicIPv6` requires a global public IPv6 source and a successful
  `tcp6` dial to a public DNS resolver before offering AAAA.

### 1.2 G-1 — Panel TLS wiring automation (bounded mechanism, D1 recommended option)
- `internal/helper/units/h2mp-server.service` gained
  `EnvironmentFile=-/etc/h2mp/server-flags.env` (missing file tolerated) and
  its `ExecStart` no longer hard-codes `--listen` (server default remains
  `127.0.0.1:8080` when no env/TLS flags exist); `CAP_NET_BIND_SERVICE` was
  added for public port 443.
- The wizard writes the bounded **non-secret** flags file (cert/key paths,
  redirect listener, trusted-proxy CIDR, Agent gateway listen/CA dir) with
  mode 0600 and restarts via the helper-scoped systemctl verbs.
- `internal/server` `runServe` env fallback (`applyServeFlagEnvironment`,
  9 `H2MP_SERVE_*` keys) uses `flag.FlagSet.Visit` so explicit argv flags win
  even when set to the default value; env fills only unset flags;
  unknown/secret keys ignored. Covered by `serve_flags_test.go`.

### 1.3 G-3/G-4 — Cloudflare preflight + address records
- `internal/acme/dnsrecords.go`: `PreflightZone` (Zone:Read + DNS:Edit probe
  via `_acme-challenge-wizard.<fqdn>` create/delete) and
  `UpsertAddressRecord` (idempotent A/AAAA create/verify, duplicate pruning,
  conflict-safe).
- Wizard stage 3 runs preflight **before** storing the token (G-3);
  panel-side equivalents exposed as wizard API endpoints
  (`POST /api/v1/wizard/dns-providers/{id}/preflight`,
  `POST /api/v1/wizard/address-records`).
- Opt-in only, default stays manual DNS; proxied A-records require explicit
  `full-strict` acknowledgement and the wizard makes **zero** zone-setting
  API calls; AAAA only after strict verified public IPv6 (global source +
  outbound `tcp6` dial). Real Cloudflare A/AAAA create, idempotent repeat and
  conflict-409 are verified (§7).

### 1.4 G-5 — Certificate expiry watch/alerting
- Seeded `certificate_expiry` alert rule (warning, 14-day threshold,
  in-app + webhook delivery) — earlier campaign work.
- New `GET /api/v1/wizard/expiring-certificates?within=<dur>` endpoint and a
  wizard report stage that prints issuer/notAfter/auto-renew state.

### 1.5 Wizard API surface (`internal/app/wizard.go`, `internal/api/handlers_wizard.go`)
- `POST /api/v1/wizard/dns-providers/{id}/preflight`
- `POST|GET /api/v1/wizard/address-records`
- `POST|GET /api/v1/wizard/panel-certificate` (+ `/tls-material`)
- `GET  /api/v1/wizard/expiring-certificates`
- `POST /api/v1/wizard/dns-verify` (resolver check used by stage 3)
- Owner-scoped permissions (`dnsprovider:write` / `certificate:read+write`);
  OpenAPI documented; issue always names certificates
  `wizard-panel-<hostname>` and reuses provider rows named `wizard-<host>`.

### 1.6 Docs
- New `docs/installer-wizard.md` (commands, flags, profiles, stage flow,
  secret handling, distribution, verification status).
- `docs/standalone-installation.md` gained a pointer to the wizard.

---

## 2. Gap grading (spec §11)

| # | Gap | Status | Evidence & limits |
|---|---|---|---|
| G-1 | Panel TLS wiring | **DONE — real-VM verified** | `EnvironmentFile=-` unit template (ExecStart omits `--listen`) + wizard flags-file writer + `applyServeFlagEnvironment` argv-wins fallback; unit/install tests green. Rebuilt bundles include the unit template and `h2mp-wizard`. |
| G-2 | Wizard orchestrator | **DONE — fresh-VM verified** | `cmd/h2mp-wizard` full stage machine, signed-bundle helper self-bootstrap, stage-persistent resume; unit + acceptance suites green. Fresh-VM root end-to-end runs P1–P4 **VERIFIED** on clean Ubuntu 24.04 WSL VMs with real Cloudflare API + Let's Encrypt staging (see §6/§7). |
| G-3 | CF token preflight | **DONE — real Cloudflare verified** | `acme.PreflightZone` + wizard preflight-before-store + panel endpoint; failure-stores-nothing and token-redaction tests green. Real Cloudflare API (`Zone:Read` + `DNS:Edit` probe) **VERIFIED** (see §6/§7; required the `/dns_records` path fix below). |
| G-4 | A/AAAA record automation | **DONE — real Cloudflare verified** | `UpsertAddressRecord` + endpoints; created/found_existing/conflict-409 tests green. Real Cloudflare A create and AAAA create/idempotent-repeat/conflict-409 **VERIFIED** via panel API in §7; test records deleted afterwards. |
| G-5 | Cert expiry alert | **DONE** | Seeded `certificate_expiry` rule + `expiring-certificates` endpoint + report stage; watch test green. Delivery channel verified at mock level only. |
| G-6 | CP-only install knob (P2) | **DONE — D4 resolved, real-VM verified** | `Options.PanelOnly` / helper `--panel-only`; wizard maps `control-plane` → `install --mode standalone --panel-only`. Real P2 run confirmed: four control binaries only, no `h2mp-agent` binary/config/state/unit, no Hysteria core binary, no `h2mp-instance@.service`; `doctor` 34 PASS with panel-only affordances. |
| G-7 | CLI cert/firewall/job/notify | **UNCHANGED (out of scope per spec)** | Spec defers to F-14; the wizard uses the API directly as instructed. |
| G-8 | Public ACME staging verification | **VERIFIED with Let's Encrypt staging** | Real DNS-01 issuance against `acme-staging-v02.api.letsencrypt.org` with a real zone-scoped Cloudflare token succeeded (P1, P2, P3-CP, P4, resume): cert issued, TLS wired, HTTPS `/healthz` 200 + HSTS, `:80` → 308 redirect. Production LE directory remains untested by design (`--staging`). |
| G-9 | Guided token-creation handoff | **DONE** | Wizard prints the §7 minimal-scope token guidance verbatim before the token prompt (`printTokenGuidance`). |

Owner decisions D1–D3, D6, D7 were resolved as the spec's recommended
defaults (EnvironmentFile mechanism; opt-in records with full-strict ack;
existing webhook channel; zone-scoped token wording). D4 was resolved by owner
instruction on 2026-12-25: P2 `control-plane` is genuinely panel-only (no
local Agent service/binary/unit/config, no Hysteria core/instance unit).

---

## 3. Test evidence (all executed, `-count=1`)

| Suite | Result | Covers |
|---|---|---|
| `go test ./cmd/h2mp-wizard/` | **ok** (~5s) | Arg parsing (defaults, validation, all flags, profile enum), state round-trip + stage markers + atomic save + corrupt-file rejection, secret helpers (env, os.Pipe fd, stdin), prompt defaults, token redaction, loopback detection, record-verb mapping, client against stub panel (cookie/CSRF/Origin contract, TOTP challenge flow, Bearer key mode, problem-detail surfacing, `waitOperation` terminal states incl. failed), full Stage-3 acceptance against real in-process panel + mock Cloudflare + mock DNS-01 ACME CA (preflight→store→A-record upsert idempotency→DNS-01 issue→TLS material→resume lookup→expiry watch→TXT cleanup), preflight-failure-stores-nothing + redaction, one-time password rotation invalidation, state-file-never-holds-secrets. |
| `go test ./internal/api/` | **ok** (~28s) | Includes new `wizard_endpoints_test.go`: auth gates, validation problems (422), strict query contract, provider store w/o token echo, wizard preflight, idempotent A-record upsert, DNS-01 panel certificate lifecycle (201 + `wizard-panel-` name + SANs + Location), TLS material (key exposure audited, cert:read+write), expiry watch, hostname resume lookup, conflict 409, out-of-zone failure. Shared m13 mock extended additively (record-list endpoint, zone `name` field). |
| `go test ./internal/acme/` | **ok** | PreflightZone/UpsertAddressRecord units. |
| `go vet ./...` | **exit 0** | Whole module (2026-12-25 verification run). |
| `go test ./...` | **exit 0** | All packages ok, including `internal/api`, `internal/app`, `internal/agentremote`, `M0StaticConstraints` (2026-12-25). |
| `go test -race ./...` | **exit 0** | Whole module under race detector (2026-12-25). |
| `release-tool verify` (standalone + agent bundles) | **exit 0** | Both rebuilt signed `1.0.0-m12` bundles verified (`928e2aa1…` standalone tar, `54fc821f…` agent tar); both include `bin/h2mp-wizard`. |
| `go test -count=15 ./cmd/h2mp-wizard` | **ok** | 72.6s (exit 0), no connection-refused flake after borrowed-fd fix. |

`internal/app/e2e_m8_m9_test.go` was previously an untracked user file that
imported `net/http` and failed the M2 boundary constraint; the fixed version
(using a raw TCP test server instead of `net/http`, already present in the
worktree) was preserved untouched and `M0StaticConstraints` now passes.

### Governance updates (required by the repo's own constraint tests)
- `internal/testutil/repo_constraints_test.go`: `cmd` layout allowlist gained
  `h2mp-wizard`; the M2 restricted-import map (`os/exec`, `net`, `net/http`,
  `net/url`) gained `cmd/h2mp-wizard/` (the wizard is a networked orchestrator
  that execs the helper, by design and per spec §10's reuse map).
- `TestM0RequiredLayout`, `TestM0SecretScan`, all M-layers: green.

### Bugs found and fixed while testing (each now covered by a test)
1. `parseWizardInstallArgs` never skipped consumed flag values — every
   `--flag value` pair re-parsed the value as a flag; CLI was unusable with
   any value flag. Fixed (`i++` per value case) + parse test.
2. `changePassword` ignored the rotated session cookies the panel returns —
   every post-rotation wizard call would have failed with a stale token.
   Fixed (cookies adopted) + covered by the real-panel login/rotation test.
3. `PreflightZone(probe=true)` validated `_acme-challenge-wizard.<fqdn>`
   through `NormalizeHostname`, which rejects underscore labels — the DNS:Edit
   probe could never succeed. Fixed (only the operator-supplied fqdn is
   normalized; the fixed probe label is constructed directly; RFC 1035 allows
   `_` labels for TXT) + covered by the acceptance preflight.
4. `--cf-base-url` reached the wizard-side probe but not the stored provider
   credential — panel-side DNS-01 would have hit real Cloudflare while the
   probe hit the override. Fixed (`createDNSProvider` now carries `api_base`).
5. `usage()` documented `--api-key` while the parser accepted only
   `--api-key-env` — both are accepted now and the help text matches.
6. A stray compiled `h2mp-wizard` binary at the repo root (build artifact)
   was removed; no binaries are committed.

---

## 4. Git state (no commits/pushes made)

- **Modified (campaign + remediation, all uncommitted):**
  `implementation/cmd/h2mp-helper/main.go`,
  `implementation/internal/acme/client.go`, `implementation/internal/acme/dns01.go`,
  `implementation/internal/agentremote/remote_integration_test.go` (WS1),
  `implementation/internal/api/m10_acme_mock_test.go`,
  `implementation/internal/api/m13_dns01_test.go`,
  `implementation/internal/api/routes.go`,
  `implementation/internal/app/alerts.go`,
  `implementation/internal/domain/platform_m9.go`,
  `implementation/internal/helper/units/h2mp-server.service`,
  `implementation/internal/install/agent.go`,
  `implementation/internal/install/agent_test.go`,
  `implementation/internal/install/doctor.go`,
  `implementation/internal/install/install.go`,
  `implementation/internal/install/install_test.go`,
  `implementation/internal/install/options.go`,
  `implementation/internal/install/restore.go`,
  `implementation/internal/release/bundle.go`,
  `implementation/internal/server/cli.go`,
  `implementation/internal/server/server.go`,
  `implementation/internal/testutil/repo_constraints_test.go`,
  `implementation/scripts/release-build.ps1`,
  `implementation/scripts/release-build.sh`,
  `implementation/docs/standalone-installation.md`.
- **Untracked (campaign + remediation):** `implementation/cmd/h2mp-wizard/`,
  `implementation/docs/installer-wizard.md`,
  `implementation/internal/acme/dnsrecords.go`,
  `implementation/internal/api/handlers_wizard.go`,
  `implementation/internal/api/wizard_endpoints_test.go`,
  `implementation/internal/app/wizard.go`,
  `implementation/internal/server/serve_flags_test.go`,
  `research/installer-automation-spec.md`,
  `research/installer-implementation-report.md`.
- **Pre-existing user working-tree changes (preserved, not authored by this
  task):** modified `architecture/implementation/gate-matrix.md`,
  `implementation/internal/helper/m6_integration_linux_test.go`,
  `implementation/web/src/views/UsersView.vue`; untracked
  `implementation/internal/app/e2e_m8_m9_test.go` (fixed version kept),
  `implementation/internal/helper/m7_accounting_gap_e2e_linux_test.go`,
  `implementation/web/tests/unit/users-view-race.test.ts`,
  `research/independent-full-project-audit.md`,
  `h2mp-acc-rootfs.tar` (disposable VM rootfs used for acceptance, preserved).
- **Temporary acceptance directories** `h2mp-w2-acc/` and `h2mp-node-rootfs/`
  are WSL2 VM disks created for the disposable VMs and are removed during
  cleanup (never committed).

## 5. Limitations / NOT VERIFIED (after remediation)

1. **Let's Encrypt production directory: NOT VERIFIED by design.** All
   acceptance used `--staging`; real Cloudflare API + real DNS-01 against
   `acme-staging-v02.api.letsencrypt.org` are verified (§7).
2. **Real nftables firewall apply through wizard stage 3b: NOT VERIFIED.**
   Real-VM runs used `--no-firewall`; nftables preflight failure/success and
   firewall rule CRUD/apply contracts are verified by tests, and the gateway
   port itself was verified reachable directly.
3. **AAAA creation on a host with real public IPv6 connectivity: NOT
   VERIFIED.** The acceptance VM had no IPv6 (strict gating correctly skipped
   AAAA); AAAA create/idempotent/conflict against real Cloudflare was verified
   via the panel API with test IPv6 values, then cleaned up.
4. **End-to-end VPN client tunnel handshake through a wizard-installed panel:
   NOT VERIFIED.** P4 verified instance config apply, unit active, real
   `hysteria` process, UDP `:24443` and stats port listening, and doctor.
5. **Certificate-expiry notification delivery** remains verified at mock level
   only (existing webhook channel).
6. The fixed `internal/app/e2e_m8_m9_test.go` (pre-existing user file, raw
   TCP test server instead of `net/http`) was preserved untouched; all tests
   including `M0StaticConstraints` pass.

---

## 6. WS2 real-VM acceptance (2026-12-24/25, disposable WSL VMs)

Environment: two disposable Ubuntu 24.04 WSL2 VMs imported from a minimal
debootstrap rootfs (`h2mp-acc` = CP/standalone/P2/P4 host; `h2mp-node` =
remote node). Signed `1.0.0-m12` bundles were rebuilt from the worktree
(`H2MP_ALLOW_DIRTY=1`, dirty=true) with the fixes below and re-signed with the
campaign key; real Cloudflare API (`deltakronecker.dpdns.org` /
`delta-kronecker.kdns.fr` zones) and real Let's Encrypt **staging** ACME were
used. All four profiles were exercised through `h2mp-wizard` as root.

### 6.1 Results

| Profile | Result | Evidence |
|---|---|---|
| **P1 standalone** | **PASS** | `h2mp-wizard install --profile standalone --staging` exit 0: bundle core pin verified (`a6890bfd…`), 4 services active, OTP relayed once via fd 3, stage 2b login + rotation, CF preflight (Zone:Read + DNS:Edit probe), DNS-01 certificate issued (LE staging, `panel.deltakronecker.dpdns.org`), TLS wired, `https://127.0.0.1/healthz` 200 + `Strict-Transport-Security: max-age=31536000`, `http://127.0.0.1/healthz` 308 → https, rotated-password login 200 `must_change_password:false`, `h2mp-helper doctor` **35/35 PASS**, leak sweep (token 0, password 0, OTP 1 by-design relay line, journal token 0), `wizard-state.json` non-secret, API key create 201 (`secret_shown_once`) + `h2mp` CLI verbs (`status`, `instance list`, `apikey list`, `user list`, `audit list`, `server list`) all exit 0 with the API key and no key echo. |
| **P2 control-plane** | **PASS (WS2: idle-agent boundary; superseded by §7 panel-only run)** | WS2 `--profile control-plane` exit 0; TLS + HSTS + redirect OK; doctor exit 0; **0 instance units, 0 hysteria processes**; however `h2mp-agent.service` active and `hysteria` binary present (idle) — the documented §4/D4 boundary at that time. The remediation §7 run is genuinely panel-only. |
| **P4 all-in-one** | **PASS** | `--profile all-in-one` exit 0 on `acc-p4.delta-kronecker.kdns.fr`; TLS + doctor OK; created an API key with `instance:operate`; `PUT /api/v1/instances/{id}/config` → 201 validated revision (platform generated self-signed instance cert); `h2mp config apply --generation 1 --yes --wait` → operation completed and started the instance; `h2mp-instance@p4-node.service` active+enabled, real `hysteria` process (`/etc/h2mp/instances/p4-node/config.yaml`) listening UDP `:24443` + TCP `127.0.0.1:29031`; doctor exit 0; no secret leak in outputs. |
| **P3 remote node** | **PASS (after product fixes + manual CP gateway flags)** | CP: `h2mp-wizard enroll --server node1` created remote server + one-time token (printed once; captured to 0600 file; not logged). Node (`h2mp-node` distro, agent bundle): `h2mp-wizard enroll --node-side … --control-plane https://acc-p4.delta-kronecker.kdns.fr:18443 --cp-ca-file … --enrollment-token-file …` exit 0; agent logged `agent_enrolled` (agent_id/server_id/control_plane_url), certificate+key 0600 on node, `h2mp-helper doctor --mode agent` all PASS (incl. `no_control_plane_binary`, `no_control_plane_unit`, `enrollment_token: absent`). CP `/api/v1/servers/{id}/health` + `/agent` show `online`; gateway `agentgw_request` 200 (heartbeat/poll/usage). Re-enroll rejected 409 `server already has an enrolled agent`. `POST /api/v1/servers/{id}/agent/revoke` → 200, status `revoked`; node agent logs `agent_heartbeat_failed code=unavailable` continuously afterwards; new enrollment token after revoke rejected 409 `server is revoked or decommissioned`. |

### 6.2 Bugs found by real-VM acceptance and fixed (uncommitted, worktree)

1. **Wizard stage-2b 401** — the OTP read from fd 3 kept its trailing `\n`
   (`Fprintln`), so the immediate bcrypt login failed. Fixed:
   `strings.TrimRight(string(oneTime), "\r\n")` (`cmd/h2mp-wizard/install.go`).
2. **Cloudflare API path wrong everywhere in `internal/acme`** —
   `CreateTXT`/`DeleteTXT`/`UpsertAddressRecord`/list used
   `/zones/{id}/records`, which Cloudflare answers 404 (`No route for that
   URI`); mocks accepted the wrong path. Fixed to `/dns_records` in
   `dns01.go`/`dnsrecords.go`; mocks updated (`cmd/h2mp-wizard/acceptance_test.go`,
   `internal/api/m13_dns01_test.go`).
3. **ACME account registration not idempotent** — a retry with an
   already-registered account key failed `acme: account already exists`.
   Fixed: continue on `xacme.ErrAccountAlreadyExists` (x/crypto has cached the
   KID) in `dns01.go` and `client.go`.
4. **Panel `WriteTimeout` 30s < synchronous DNS-01 issuance (~65s)** — the
   wizard received a bare EOF while the server finished later. Fixed:
   `WriteTimeout: 150s` in `internal/server/server.go`.
5. **Wizard's default public port 443 un-bindable** — `h2mp-server.service`
   runs as unprivileged `h2mp` with no capability. Fixed:
   `CapabilityBoundingSet=CAP_NET_BIND_SERVICE` +
   `AmbientCapabilities=CAP_NET_BIND_SERVICE` (same pattern as
   `h2mp-instance@.service`).
6. **TLS material unreadable by the panel service** — wizard wrote
   root-only `0600` files under root-only `/etc/h2mp/certs` (which must stay
   `0700 root:root` per helper allowlist). Fixed: panel TLS material now lives
   in `/etc/h2mp/panel-tls/` (`0750 root:h2mp`, files `0640 root:h2mp`),
   created by `prepareDirectories`, allowed by `checkNoForeignFiles`, checked
   by doctor (`panel_tls_dir`).
7. **Local HTTPS check raced the restart** — `httpsCheck` did one immediate GET
   after `systemctl restart`; the server needs ~1–2s. Fixed: retry loop
   (30s local / 10s public).
8. **DNS-01 propagation check poisoned its own resolver** — the first TXT
   lookup ran immediately after record creation; Cloudflare edges (and
   recursive resolvers) cached the pre-publish NXDOMAIN for the zone's SOA
   negative TTL (1800s), so the whole 60s wait failed despite correct DNS.
   Fixed: query the zone's authoritative nameservers directly
   (`authoritativeResolvers`, fallback default resolver) and wait an 8s grace
   period before the first lookup. Verified by A/B probe (early query →
   NXDOMAIN persists; 8s-delayed query → found immediately).
9. **`h2mp-wizard enroll --node-side` was unreachable** — the CP-side flag
   parser rejected `--bundle`/`--public-key`/… before dispatching to
   `enrollNodeSide`. Fixed: pre-scan `--node-side` (unless `--help`) and
   dispatch before CP-side parsing (`cmd/h2mp-wizard/enroll.go`).

### 6.3 Residual gaps reported by WS2 — all resolved in §7 remediation

- **Wizard self-bootstrap** — FIXED: verified signed bundle, installs
  `bundle/bin/h2mp-helper` when missing/different; used by install and
  `enroll --node-side`.
- **Remote-agent gateway not wired** — FIXED: stage 3 writes
  `H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443` and
  `H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca`, waits for the listener;
  firewall opens 8443; `agent-ca` allowed by `checkNoForeignFiles`.
- **Wizard not in release bundle** — FIXED: `bin/h2mp-wizard` in both
  standalone and agent bundles (`RequiredBundleBinaries` + build scripts).
- **State saved only at end / resume blocked by port 8080** — FIXED:
  per-stage persistence, resume skips done stages, re-auth without repeating
  rotation, port-8080 check relaxed when `install.json` exists; `--upgrade`
  forces upgrade on completed install. Real mid-DNS interruption/resume tested
  in §7.
- **`nftables` undocumented prerequisite** — FIXED: stage 0 explicit check
  with distro install hint (fail-fast before mutation).
- **P2 idle local agent** — FIXED: D4 resolved as panel-only
  (`Options.PanelOnly` / `--panel-only`); doctor panel-only checks.
- **`server-flags.env` precedence mismatch** — FIXED: unit ExecStart omits
  `--listen`; `applyServeFlagEnvironment` uses `fs.Visit` so explicit argv
  wins even at default; env fills unset keys.
- **Wizard test flake** — FIXED: root cause was `readSecretFD` closing a
  caller-owned fd while an `os.File` finalizer later closed a reused fd
  (killing an httptest listener); fixed with the `borrowedSecretFiles` pattern.
  `-count=15` passes.
- **CF zone anomaly (environment)**: zone `deltakronecker.dpdns.org` stopped
  propagating newly created records on 2026-12-25 ~03:00 UTC (even apex TXT),
  while `delta-kronecker.kdns.fr` in the same account worked; remediation
  runs used `delta-kronecker.kdns.fr`. Not a product issue.
- **WSL NAT DNS proxy** (`10.255.255.254`) was flaky for Go lookups inside the
  VM; acceptance used `1.1.1.1`/`8.8.8.8` for the VM resolver (environment
  configuration, not a product change).

---

## 7. H2MP installer remediation (2026-12-25)

Release-preparation version identifier for this work: **`1.0.0-m13.2`**
(local release candidate, not published; signed with the disposable campaign
Ed25519 key).

Scope: resolve all ten findings from the real-VM acceptance report while
preserving existing E2E coverage and user changes. No commits, pushes, tags or
releases were made.

### 7.1 Implemented remediation

1. **D4 / P2 genuinely panel-only.** `Options.PanelOnly` (helper `--panel-only`)
   installs only `h2mp`, `h2mp-helper`, `h2mp-authd`, `h2mp-server`; skips the
   Hysteria core download/binary, agent config/state/runtime directories,
   `h2mp-agent.service` and `h2mp-instance@.service`. Metadata/profile records
   `control-plane-only`; restore/upgrade/uninstall and doctor understand it
   (doctor emits `core_binary`, `agent_binary_absent`, `agent_config_absent`,
   `unit_h2mp-agent.service_absent`, `unit_h2mp-instance@.service_absent`,
   four-binaries check). Wizard `--profile control-plane` passes the flag.
2. **Wizard-wired remote Agent Gateway.** Stage 3 writes
   `H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443` and
   `H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca` into
   `/etc/h2mp/server-flags.env`, verifies the gateway TCP listener after
   restart, and firewall stage opens TCP 80/443/8443. `agent-ca` is in the
   helper's `checkNoForeignFiles` allowlist. No manual flags edits are needed
   for P3.
3. **Wizard self-bootstrap.** `cmd/h2mp-wizard/bootstrap.go` verifies the
   signed bundle (`install.VerifyBundle` / `VerifyAgentBundle`) and installs
   `bundle/bin/h2mp-helper` to `/usr/local/lib/h2mp/h2mp-helper` when missing
   or different, before install preflight and before `enroll --node-side`.
4. **Wizard shipped in bundles + signature verification.** Both standalone
   and agent bundles build and include `bin/h2mp-wizard`;
   `release.RequiredBundleBinaries` requires it; install copies it to
   `/usr/local/bin/h2mp-wizard`; uninstall removes it. Rebuilt signed bundles
   pass `release-tool verify`:
   standalone tar `928e2aa1387f67f28a13c2d1ae2eb10e7f41d17782b03810c72358c4780f4fc1`
   (manifest `f45db22b…`), agent tar
   `54fc821f2aca5840b60e59710ddc8c88be21a72c0573b04fca8f7d841e071080`
   (manifest `58c45631…`).
5. **Durable state + real resume + no port-8080 failure.** State is saved
   atomically after each stage/milestone (`install`, `login`, `dns`,
   `certificate`, `tls`, `firewall`, `report`). Resume skips completed stages,
   re-authenticates with the rotated admin password or API key without
   repeating bootstrap/rotation, and skips the port-8080 preflight when
   `/var/lib/h2mp/install.json` exists. New `--upgrade` forces upgrade on a
   completed install; completed-install reruns default to verify/upgrade.
6. **nftables prerequisite handling.** Wizard stage 0 checks `/usr/sbin/nft`
   and fails fast with distro install hints before any mutation; helper install
   error text carries the same hint.
7. **EnvironmentFile/argv precedence.** `h2mp-server.service` ExecStart omits
   `--listen` (server default remains `127.0.0.1:8080`).
   `applyServeFlagEnvironment` uses `fs.Visit`: explicit argv flags win even at
   the default value, env fills unset keys, unknown keys ignored. Added
   `internal/server/serve_flags_test.go`.
8. **Wizard connection-refused flake.** Root cause: `readSecretFD` closed a
   caller-owned fd while an `*os.File` finalizer later closed a reused fd,
   killing an in-process `httptest` listener. Fixed with the
   `borrowedSecretFiles` ownership pattern (matching `internal/cli`).
   `go test -count=15 ./cmd/h2mp-wizard` passed (72.6s, exit 0).
9. **FixedClock/API tests + e2e reconciliation.** Mock ACME constructors take
   `now` and use `e.clock.Now()` for leaf `NotBefore/NotAfter`
   (`m10_acme_mock_test.go`, `m13_dns01_test.go`,
   `wizard_endpoints_test.go`). The fixed `internal/app/e2e_m8_m9_test.go`
   (raw TCP test server, no `net/http`) was left untouched; `M0StaticConstraints`
   passes.
10. **IPv4/IPv6 + real CF A/AAAA upsert.** `publicIPv4` rejects
    private/loopback/link-local addresses; `isPublicIPv6` +
    `detectPublicIPv6` require a global public IPv6 source and a successful
    `tcp6` dial to a public resolver on port 443 before offering AAAA.
    Real Cloudflare A/AAAA upsert (create, idempotent, conflict) verified via
    the panel API. DNS-01 propagation now resolves authoritative NS hostnames
    to concrete IPv4/IPv6 addresses and prefers IPv4, fixing IPv4-only hosts
    (the acceptance VM initially timed out trying an IPv6 NS address).

### 7.2 Real-VM acceptance results (remediation)

Environment: fresh disposable Ubuntu 24.04 WSL2 VMs imported from the clean
debootstrap rootfs (`h2mp-acc`, `h2mp-node`), signed remediated bundles, real
Cloudflare API (zone `delta-kronecker.kdns.fr`) and real Let's Encrypt
**staging** ACME. P3 used cross-distro relay/proxy plumbing only for WSL NAT
reachability (test environment, not product code). Sanitized captured logs:
`research/installer-remediation-evidence/acceptance.md`.

| Check | Result | Evidence |
|---|---|---|
| Negative `nftables` preflight | **PASS** | Fresh VM without `nft`: wizard exit 1, message `nftables is required (missing /usr/sbin/nft); install it first...`, no mutation. After `apt-get install -y nftables` install proceeded. |
| **P1 standalone** (real CF + LE staging) | **PASS** | `h2mp-wizard install --profile standalone --staging --no-firewall --yes` exit 0; bundle contains `h2mp-wizard`; marker `helper bootstrapped from verified bundle 1.0.0-m12`; CF preflight OK; real A record upsert `203.0.113.12 (created)`; IPv6 strict gating skipped AAAA; LE staging cert issued; `server-flags.env` includes TLS + `AGENT_LISTEN=0.0.0.0:8443` + `AGENT_CA_DIR=/var/lib/h2mp/agent-ca`; listeners `*:443`, `*:8443`, `*:80`; `https://127.0.0.1/healthz` 200 + `strict-transport-security: max-age=31536000`, HTTP 308; 4 services active; helper+wizard binaries present; doctor exit 0 **35 PASS**; rotated login 200 `must_change_password:false`; leak sweep token 0, password 0, OTP 1 by-design stdout line, journal token 0; state has all 7 stages. |
| **P2 control-plane (panel-only)** | **PASS** | `--profile control-plane` exit 0; plan says `panel-only: no local Agent service or Hysteria core`; `/usr/local/lib/h2mp` has only `h2mp h2mp-authd h2mp-helper h2mp-server`; `h2mp-agent`, `hysteria`, `h2mp-agent.service`, `h2mp-instance@.service`, `/etc/h2mp/agent.json`, `/var/lib/h2mp-agent`, `/run/h2mp-agent` all absent; `h2mp-agent=inactive (not-found)`; helper/authd/server active+enabled; listeners 443/8443/80; HTTPS 200, HTTP 308; doctor exit 0 **34 PASS** including `core_binary`, `binaries` (four), `agent_binary_absent`, `agent_config_absent`, `unit_*_absent`; rotated login 200; token/password leak 0. |
| **P4 all-in-one + local instance** | **PASS** | `--profile all-in-one` exit 0; doctor exit 0 **35 PASS**; HTTPS 200, HTTP 308; API key created 201; `h2mp instance create` exit 0; `PUT config` 201 generation 2; `h2mp config apply --generation 1 --yes --wait` exit 0 (config apply started the instance; explicit `instance start` returned exit 5 `conflict: instance is already running`, expected); `h2mp-instance@p4-node.service` loaded active running, enabled; real `hysteria` PID listening UDP `:24443` and stats TCP `127.0.0.1:29031`; instance status `running`; API key leak across CLI outputs 0; password canary absent from output. |
| **P3 remote node (no manual gateway flags/helper copy)** | **PASS** | CP `control-plane` install exit 0; CP `enroll` exit 0 with token file 0600; node first `enroll --node-side` exited 1 only at missing `nftables` (after self-bootstrapping helper — proving bootstrap); after installing nftables retry exit 0: agent enrolled remote (`control_plane_url=https://rem-p3…:18443`), node `h2mp-agent`/`h2mp-authd`/`h2mp-helper` active, `doctor --mode agent` exit 0 all PASS; CP `servers` shows `node1` + health/agent `online`; CP journal `agentgw_remote_request` 200 (heartbeat/accounting/channel); re-enroll 409 `server already has an enrolled agent`; revoke 200 → status `revoked`; gateway 403 denials afterwards; new enrollment token after revoke 409. |
| **Mid-run resume** | **PASS** | Wizard killed with SIGKILL immediately after `dns` state saved: state `stages_done=[install,login,dns]`, panel still listening `127.0.0.1:8080`. Rerun with `env -u H2MP_CF_TOKEN` exit 0: skipped port preflight (existing install), skipped install/login/DNS stage, prompted rotated admin password, issued panel cert, wired TLS, verified gateway, doctor **35 PASS**, state all 7 stages, HTTPS 200/HTTP 308, token/password leak 0. |
| **Real CF A/AAAA upsert** | **PASS** | Via real panel API: A create confirmed in CF list (`rem-p1c… A 203.0.113.12`); AAAA `2001:db8::10` → 200 `created:true`; repeat → 200 `found_existing`, `created:false`; conflicting `2001:db8::11` → 409 conflict detail; CF list showed A+AAAA; AAAA cleanup 200. All 4 test A records deleted, `leftover-test-records []`. |
| **Flag precedence** | **PASS** | `serve_flags_test.go` covers argv-wins-even-at-default, env fills unset, unknown ignored; real stack used env flags for TLS/443/80/8443 while unit ExecStart has no `--listen`; all wizard-started panels healthy. |
| **Automated suites** | **PASS** | `go vet ./...` exit 0; `go test ./...` exit 0; `go test -race ./...` exit 0; focused `-count=1` suites exit 0; `release-tool verify` standalone exit 0 and agent exit 0; `M0StaticConstraints` exit 0. |
| **Wizard flake** | **PASS** | `go test -count=15 ./cmd/h2mp-wizard` ok 72.6s exit 0; full package runs green in test/race runs. |

**Not verified in remediation:** Let's Encrypt production directory (used
staging by design); real nftables firewall apply via wizard stage 3b (runs
used `--no-firewall`); AAAA auto-configuration on a host with real public IPv6
connectivity (gating unit-tested; CF AAAA upsert verified via panel API);
end-to-end VPN client tunnel handshake through a wizard-installed panel.

### 7.3 Security and cleanup

- Cloudflare token was supplied via 0600 file and environment only; never
  printed, logged, placed in argv, or committed (leak sweeps token 0 in wizard
  logs and panel journal).
- Test A records for `rem-p1`, `rem-p1b`, `rem-p1c`, `rem-rsm` were deleted
  through the Cloudflare API; no test DNS records remain.
- Disposable VMs (`h2mp-acc`, `h2mp-node`) and WSL disks were unregistered and
  removed; the Windows-side proxy was stopped. The rootfs tar
  `h2mp-acc-rootfs.tar` was preserved.
- **Recommendation:** revoke/rotate the Cloudflare API token used for this
  acceptance run now that testing is complete.

### 7.4 Remaining blockers

None of the mandatory installer acceptance profiles or remediation
requirements remain unresolved. The unverified items listed in §5/§7.2 are
explicit scope boundaries (production ACME, real firewall apply, real IPv6
host AAAA, VPN data-plane handshake), not failures.
