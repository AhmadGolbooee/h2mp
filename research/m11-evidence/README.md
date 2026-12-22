# M11 Evidence Index — Standalone Release (Mode A)

> **Git identity migration / rebuilt release note (2026-12-22):** all existing
> project commits were rewritten to author/committer `AhmadGolbooee
> <golbouei@gmail.com>` (mapping in
> `research/git-history-rewrite-map.csv`). The active M11 release was rebuilt
> from rewritten commit `88eaf677b912970e1abe0bd20bc9f1850ad5d64e`
> (`dirty:false`, manifest SHA-256
> `26d24390b2802dadb173185093d9702d8a2a34905716a6e8802119c9d5d48f45`, tar.gz
> SHA-256 `927decac21b8e6d946bf35d64350bd49d1005e41ace46b01d8b109130e3cf361`)
> with the existing M11 Ed25519 test signing identity. The logs and small
> release evidence in this directory were refreshed from that rewritten clean
> build; earlier pre-rewrite commit identifiers in historical reports are
> retained for provenance and mapped in the rewrite CSV. Current publication
> evidence is under `research/publication-evidence/`.

All executable evidence below was produced from the committed M11
implementation (current rewritten release built from commit `88eaf67`, clean
tree, version `1.0.0-m11`, build date `2026-12-22T01:37:31Z`) on Windows + Go
1.27.3 and disposable WSL2 Ubuntu 24.04.5 LTS root (systemd 255, nftables
1.0.9, PostgreSQL 16.2). No production firewall, certificate, CA, port or
service was modified; no production ACME CA was contacted; no production
signing key was used or committed. The WSL environment was reset/purged
between scenarios and at completion.

## Evidence files (`research/m11-evidence/logs/`)

| File | Content / result |
|---|---|
| `gofmt.log` | `gofmt -l .` clean: **PASS** |
| `go-vet.log` | `go vet ./...` no findings (RC=0): **PASS** |
| `go-test-windows.log` | `go test -count=1 ./...` full suite incl. new `internal/release`, `internal/install`, CLI backup/restore/update, agent poll deep-payload test, existing M0–M10 tests (RC=0): **PASS** |
| `go-test-race.log` | `CGO_ENABLED=1 go test -race ./...` failed to build `runtime/cgo` (gcc not installed): **NOT VERIFIED** (not a product test failure) |
| `static-check.log` | M0/M1 layout, static constraints/import allowlists, secret scan, provenance: **PASS** |
| `ci-windows.log` | `scripts/ci.ps1`: gofmt, vet, full tests, race attempt (NOT VERIFIED), fuzz, static/secret/provenance, build, M0 acceptance: **CI: PASS** |
| `frontend-typecheck.log` | `npm run typecheck` (vue-tsc strict): **PASS** |
| `frontend-lint.log` | `npm run lint` (ESLint zero warnings): **PASS** |
| `frontend-unit.log` | `npm test` (Vitest 5 files / 23 tests): **PASS** |
| `frontend-build.log` | `npm run build` (strict CSP external assets → committed `internal/web/dist`): **PASS** |
| `release-build-a.log` / `release-build-b.log` | Two clean builds of the same committed tree/build date into separate output directories: **PASS**; version `1.0.0-m11`, commit `d00ba3a…`, `dirty: false`, Core pin verified |
| `release-reproducibility.log` | All artifacts, `manifest.json`, `manifest.sig` and tar.gz compared byte-for-byte across builds: `DIFFERENCES=0`; manifest SHA-256 `cd1350836138d976db38f2b007d32541e52211538f1fd247a4dc5b1d1768382d`; tar.gz SHA-256 `c4f22f9d74a08084e9b8d2ad1ad746a959807315f205905bba19a4de8b64faaf`: **PASS** |
| `linux-install-release-tests.log` | Linux `internal/install` full tests (bundle layout/unit validation, offline restore manual/automated/wrong key/tamper, uninstall retention/purge confirmation, upgrade rollback on injected migration and health failures, successful upgrade with pre-upgrade backup, schema v8→v9 migration preserving data, foreign-file checks) + `internal/release` tests/fuzz: **PASS** |
| `linux-agent-tests.log` | Linux `internal/agent` + `internal/agentgw` tests incl. new deep firewall PollResponse decode regression: **PASS** |
| `linux-m0-m10-regression.log` | Linux cross-compiled API/app/server/CLI/backup/schedule/monitor/logging/clientconfig/web regression binaries all `PASS` (RC=0): **PASS** |
| `postgres-linux-regression.log` | Linux SQLite/crypto contracts + PostgreSQL 16.2 full store contracts/migrations incl. M10 (`LINUX_TEST_RC=0`): **PASS** |
| `m10-root-netns-firewall.log` | Isolated `unshare -n` root firewall range/redirect/rollback/preservation test: **PASS** |
| `m10-real-core-hopping-e2e.log` | Two-namespace real pinned Core port-hopping E2E: **PASS** (6.47s) |
| `m11-standalone-e2e.log` | `run_m11_e2e.sh part1` on installed WSL2 host: negative install/upgrade checks, fresh/idempotent/interrupted install, custody/users/listeners/doctor, secret canary scans, posture tamper detection, socket peer permissions, systemd verify/security, real Core E2E (echo pre/post cert hot reload with unchanged PID, accounting/quota, firewall apply/observe/real nftables/rollback, port check, hopping apply/disable), authd/CP/Agent/Helper outage survival, SIGKILL/WAL recovery, backup verify/preview/isolated restore/offline restore separate DB, same-version upgrade with encrypted pre-upgrade backup/data/Core echo, purge uninstall + unrelated table preservation, clean-host restore with escrowed master key + Agent identity re-bootstrap + instance config re-apply + real Core echo + doctor, default uninstall retention + idempotent rerun + retained-data reinstall, final purge and final fresh install: **PASS** |
| `playwright-installed-panel.log` | Existing M10 network spec + M9 platform specs (CSP/cookies/storage/keyboard/mobile, users/groups/notes/timeline/bulk/search/subscriptions, monitoring/alerts/backups/settings/logs/analytics/security/audit/API explorer/jobs, Axe WCAG A/AA) against the real installed panel via test-only loopback relay: **5 passed** |
| `reboot-persistence.log` | Actual WSL `wsl --shutdown` + relaunch: fixed units active/enabled, Core `h2mp-instance@e2e-node` active/enabled, authd/Agent health ok, real pinned Core echo succeeds; then disposable host cleanup: **PASS** |
| `m11-linux-tests.log` | Orchestrator summary (`scripts/m11-linux-tests.ps1`): **M11 LINUX TESTS: PASS** |
| `start-panel-relay.log` / `stage-test-keys.log` | Test-only relay/key staging helper output (no secrets logged) |

Small release evidence committed under `research/m11-evidence/release/`:
`manifest.json`, `manifest.sig`, `public.key` (disposable test public key),
`SHA256SUMS`, `sbom.json`, `BUILD-INFO.txt`, `DEPENDENCY-INVENTORY.md`,
`RELEASE-NOTES.md`. No private key, binaries or tar.gz are committed.

## Reproduce

- `implementation/scripts/release-build.ps1` (or `.sh`) twice into separate
  output directories with identical version/commit/build date; compare hashes.
- `implementation/scripts/m11-linux-tests.ps1 -BundleTar <tar.gz> -PublicKey
  <trusted.pub> -SigningKey <disposable.key>` (requires WSL2 Ubuntu 24.04,
  Go, Node/Playwright, portable PostgreSQL 16.2 as in prior harnesses).
- `research/m11-evidence/run_m11_e2e.sh part1|post|cleanup` (root WSL2
  disposable host; part1 followed by Playwright on port 18080 relay, then
  `wsl --shutdown`, then post).
- `research/m11-evidence/m11_api_e2e.py` (installed API/Core E2E),
  `research/m11-evidence/wsl_tcp_relay.py` (test-only loopback relay).
- `implementation/scripts/ci.ps1`, `implementation/scripts/static-check.ps1`,
  frontend npm commands.

## Key security/verification notes

- Core remains the unmodified pinned official Hysteria 2 v2.14.1
  (`9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
  `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size
  `25313440`).
- Single master key `/var/lib/h2mp/master.key` (`h2mp:h2mp 0600`, 32 bytes);
  Agent state is `/var/lib/h2mp-agent` (`h2mp-agent:h2mp-agent 0700`) as a
  recorded layout adjustment for privilege separation.
- Secret canary scans covered first-run admin secret, Owner password, manual
  backup recovery key, master key hex/base64 across journal, configs/state,
  CLI outputs, harness outputs and backup archive; no leaks found. Private
  signing key never entered the repository or bundle.
- Observed fail-closed behavior: quota-checked authd offline path denies with
  `agent_accounting_unavailable` if both Control Plane and Agent local
  accounting are unavailable; existing Core process remains independent.
- Unsupported distro (Debian bind-mount in private mount namespace) rejected;
  non-root, wrong key, unsigned, tampered, conflicting file, symlink,
  downgrade, min-version, missing/unhardened unit, invalid config rejected.
- Full-node DR is not claimed; clean-host drill requires separate master key
  escrow, Agent identity re-bootstrap and instance/authd re-materialization.
