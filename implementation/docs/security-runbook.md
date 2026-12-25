# H2MP Security Runbook (M13)

This runbook is for the personal-use operator of an H2MP deployment (Mode A
Standalone or Mode B Centralized). It complements `threat-model.md`,
`standalone-configuration.md`, `key-custody-and-dr.md` and
`known-limitations.md`. All commands are local; no remote script execution is
part of the product.

## 1. Fresh-install security checklist

1. Verify the signed release bundle out-of-band:
   - trust the release public key from a separate channel, not only the
     `public.key` inside the bundle;
   - verify manifest signature and artifact hashes (`h2mp update verify
     --bundle <bundle> --public-key <trusted.pub>`, `sha256sum -c SHA256SUMS`);
   - confirm pinned Core v2.14.1 hash/size before install.
2. Install with the guided wizard (`h2mp-wizard install ...`, which rotates
   the one-time Owner credential during install) or with a root-only secret
   channel (`h2mp-helper install ... --secret-fd 3
   3>/root/h2mp-admin-secret.txt` or TTY); never pass secrets in argv. With
   the manual flow, immediately change the one-time Owner password at first
   login and remove the secret file. The wizard self-bootstraps the verified
   helper from the bundle; the host must have `nftables` installed.
3. Run `/usr/local/lib/h2mp/h2mp-helper doctor --json` and require `ok=true`.
   Verify:
   - users `h2mp`, `h2mp-agent`, `h2mp-authd`, `hysteria` exist with nologin
     shells (Control Plane-only omits the local Agent/core runtime); only
     `h2mp-helper` runs as root;
   - `/etc/h2mp` `0751 root:root`, state dirs `0700`, keys `0600`, configs
     `0640/0600`, Unix sockets `0660`;
   - units contain the hardening directives and Core unit contains
     `--disable-update-check` and `HYSTERIA_DISABLE_UPDATE_CHECK=1`;
   - panel is loopback-only `127.0.0.1:8080` when no TLS stage ran, or uses
     wizard-managed TLS on `:443` with `/etc/h2mp/panel-tls/` and
     `/etc/h2mp/server-flags.env`; explicit `h2mp-server` argv flags take
     precedence over the env file.
4. For remote panel access, use the wizard TLS stage (Let's Encrypt DNS-01 via
   Cloudflare; use `--staging` for validation, production issuance is not
   verified in acceptance), an SSH tunnel (for `--no-tls` loopback installs), or
   an operator-managed reverse proxy. `--http-redirect 0.0.0.0:80` (or the
   wizard-written value) redirects plaintext HTTP to HTTPS and never accepts
   credentials. M13 TLS scan verified TLS 1.2/1.3, HSTS, CSP/security headers,
   rejection of TLS 1.0/1.1 and plaintext HTTP on the TLS listener; the
   installer acceptance verified HTTPS 200 + HSTS + HTTP 308 redirect and the
   remote Agent gateway listener on `0.0.0.0:8443`.
5. Escrow `/var/lib/h2mp/master.key` offline separately from backups; record
   recovery-key custody separately. See `key-custody-and-dr.md`.

## 2. Routine verification and monitoring

- Watch `/healthz`, `/readyz`, authenticated `/api/v1/system/health` (database,
  authd, local Agent dependencies), `h2mp-helper doctor`, systemd unit health
  and disk free space. In-app alerts cover low disk/resource/accounting gaps.
  Configure a minimal external webhook channel via
  `POST /api/v1/notification-channels` (write-only HMAC secret, SSRF-hardened
  HTTPS target, test-send and delivery history); full channel catalogue/email
  remains P2 backlog.
- Review `/api/v1/audit-events` and security dashboard; audit is append-only and
  hash-chained. Verify audit chain integrity with the application checks/tests
  after restore or upgrade.
- Keep `metrics_retention_days`/`backup_retention_days` appropriate and monitor
  storage growth using `storage-and-retention.md`. Disk-full behavior is safe
  but service writes can fail when the filesystem is full.
- Use signed release updates only; verify with the new bundle's helper and keep
  the pre-upgrade snapshot/backup until health and data checks pass. The
  retention job purges metrics/alerts/backups, audit/security events, raw usage
  and usage rollups according to `internal/config/retention.go`; audit
  tombstones preserve chain verification and day rollups preserve quota totals.
- Configure DNS-01 only with a scoped provider API token stored through
  `POST /api/v1/dns-providers`/the wizard (encrypted at rest, never
  returned/logged). Real Cloudflare DNS-01 and Let's Encrypt **staging**
  issuance were verified in disposable VMs; Let's Encrypt production issuance
  remains unverified and requires owner validation. Real firewall apply via the
  wizard stage was not verified (use provider/host firewall rules and
  `--no-firewall` unless explicitly testing).

## 3. Secret and credential rotation

- **Owner/administrator passwords:** change via authenticated API/UI/CLI;
  sessions are revoked on password change/disable; use strong unique phrases,
  TOTP where enabled, and review API keys/sessions.
- **Client credentials/subscription tokens:** rotate/revoke via user/subscription
  workflows; old credentials/tokens stop working immediately for new
  subscriptions/configs; Core kick/authd denial handles active sessions within
  the documented poll bound. Never reuse credentials across roles/users.
- **Agent mTLS certificates:** enroll with one-time token; certificates rotate
  before expiry with overlap; revoke compromised Agent immediately via server
  revoke/decommission (DB revocation checked per request; in-flight long-poll
  woken). Agent private keys are `0600` under `/var/lib/h2mp-agent/tls`.
- **Master key rotation/rewrap:** use `h2mp-server rotate-key --master-key
  <old> --new-master-key <new> [--dry-run]` as documented in
  `key-custody-and-dr.md`; it re-wraps all envelope-encrypted DB values,
  atomically swaps the key file and keeps `<old>.previous` as old-key escrow.
  Preserve old escrow until old automated backups expire; run a verified backup
  and dry-run first. Restart services/authd after rotation.
- **Sensitive actions / step-up:** restore and update operations require a
  recent session-bound re-authentication. Obtain it with
  `POST /api/v1/auth/step-up` (`current_password`, plus `code` when TOTP is
  enabled) or CLI `h2mp auth step-up --password-env <VAR>`; default grant TTL is
  5 minutes and is cleared on logout/session rotation/revocation/password
  change. API keys are not accepted for interactive step-up-protected routes.
- **Backup recovery keys:** manual archives require an operator recovery key
  supplied via env/FD/stdin/TTY (never argv); change/rotate by creating new
  backups and retiring old archives under retention. Wrong/missing keys fail
  closed.

## 4. Incident response

1. **Contain:** if an admin account is compromised, disable it/revoke sessions
   and API keys; if an Agent is compromised, revoke the server/Agent credential
   and remove queued/remote tasks; if the host is compromised, isolate it and
   treat the master key, DB and backups as exposed.
2. **Preserve evidence:** export/copy audit events, logs and relevant DB/backup
   files read-only; do not overwrite the only copy. Do not paste secrets into
   tickets/logs.
3. **Eradicate/recover:** restore from a verified encrypted backup onto a clean
   host per `backup-and-recovery.md`/`key-custody-and-dr.md`; rotate master key
   and all credentials if key exposure is possible; re-materialize instances
   and issue new certificates as needed; verify `h2mp-helper doctor`, health,
   audit chain and real Core connectivity.
4. **Review:** document cause, affected data/keys, containment, recovery
   evidence and follow-up hardening; update accepted risks if needed.

## 5. Host and network hardening

- Keep only intended public listeners: panel TLS (if non-loopback), Core QUIC
  UDP listener(s) and optional port-hopping/masquerade ranges. Stats, authd,
  Agent, helper and control sockets are loopback/Unix-only; never expose them.
- Managed firewall uses only the dedicated `inet h2mp` table and preserves
  unrelated IPv4/IPv6 rules; verify before/after changes and rollback snapshots.
  Unrelated rules are preserved; resolver/global flush operations are rejected.
- Keep NTP/clock sync enabled (offline TTL/signature skew checks); monitor
  clock drift. Restrict SSH/OS access independently; H2MP does not manage SSH.
- Do not run a root shell wrapper or invent additional privileged helpers; the
  typed helper RPC is the only root boundary.

## 6. Security verification commands

Use the repository test/evidence harnesses on disposable environments; never
point destructive drills at production data:

```bash
# Full suites and race (WSL2/Linux with gcc)
cd implementation && go test -count=1 ./...
CGO_ENABLED=1 go test -race -count=1 ./...

# Static/provenance/secret constraints
go test -count=1 ./internal/testutil -run 'TestM[01](RequiredLayout|StaticConstraints|SecretScan|Provenance)$'

# Dependency vulnerability scan (when installed)
govulncheck ./...
npm audit --omit=dev --json   # in implementation/web

# Installed-host posture/doctor and TLS/port scan on disposable host
h2mp-helper doctor --json
# see research/m13-evidence/final-verification/scripts/m13_posture_tls.sh
```

M13 evidence and remaining verification limitations (independent pen-test not
performed, arm64/bare-metal not verified) are recorded in
`research/m13-evidence/final-verification/README.md`.
