# Phase 4 — Official Hysteria Core Validation (WP2)

- **Status:** COMPLETE (2026-12-19). Controlled validation executed against the pinned official core; no production deployment.
- **Official source pin:** `repositories/apernet-hysteria` at commit `9e099131c474a699d2c310bab676d0d717c497f0` (worktree clean, repo untouched), tags `app/v2.14.1`, `core/v2.14.1`, `extras/v2.14.1`, commit date 2026-12-15.
- **Test artifact:** official source exported read-only with `git archive` into OS temp, built for Linux amd64 with Go 1.27.3 (`CGO_ENABLED=0`), SHA-256 `67209c6f3d475e9791d8c71fac3729b31a4f03ff454ed690a8228f3b80c6fc8b`. No source edits.
- **Test harness:** `validation-poc/wp2_core/run_wp2.py` (WSL2 Ubuntu 24.04, loopback-only ephemeral ports, throwaway CA/certs generated at run time, temporary configs, all invocations passed `--disable-update-check`).
- **Evidence:** `validation-poc/results/wp2_core_results.json`, `validation-poc/results/wp2_run.log`.
- **Not a production test:** single host, loopback, one core version, one architecture, Linux only; no real ACME, DNS, firewall, systemd, or public-network exposure.

## 1. Results summary

| Area | Test executed | Observed result | Verdict |
|---|---|---|---|
| CLI / version | `version`, `--help`, `server --help` | `version` works; binary built without release ldflags reports `Version: Unknown`; no `check` command in root command list | **Observed** |
| Config validation | Six invalid server configs via `hysteria server -c` | All exited rc=1 before startup with field errors: `tls: must set either tls or acme`; `tls: cannot set both tls and acme`; `tls.sniGuard: unsupported SNI guard`; `auth.type: empty auth type`; `auth.http.url: empty auth http url`; `tls.cert: stat /nonexistent/nope.crt: no such file or directory` | **Startup-only validation confirmed** |
| Data plane baseline | Loopback server + client TCP forwarding echo | 18-byte payload echoed; `/traffic` returned `{"user-001":{"tx":18,"rx":18}}` | **Passed** |
| Auth callback shape | Capture HTTP POST from core | JSON keys exactly `addr`, `auth`, `tx`; `Content-Type: application/json`; `addr` was peer `127.0.0.1:<ephemeral>`; `tx=0` initial; response `{"ok":true,"id":"user-001"}` mapped to stats key `user-001` | **Validated** |
| Auth callback cadence | Open additional TCP forwarding streams on same QUIC connection | Callback count stayed 1; increased after disconnect/kick and on new connection | **Per QUIC connection, not per stream** |
| Wrong credential | Client with wrong token against auth server returning HTTP 200 `{"ok":false}` | Client fatal: `authentication error, HTTP status code: 404`; no forwarding | **Rejected** |
| Stats API authentication | Request `/traffic` without secret; source `extras/trafficlogger/http.go:103` | HTTP 401 `unauthorized` when secret set; header is exact `Authorization: <secret>` (not Bearer); source skips auth check when secret is empty | **Validated; non-empty secret mandatory** |
| Stats `/traffic` semantics | Poll with and without `?clear=true`, then send more bytes | Without clear repeats cumulative `18/18`; with clear returns current `18/18` then next poll `{}`; further data reported cumulative `32/32` | **Cumulative in-memory map; clear destructive** |
| `/online` semantics | `/online` after clear, kick, disconnect, restart | Unaffected by `/traffic?clear=true`; `{"user-001":1}` while connected; after disconnect `{}`; after server restart `{}` | **In-memory; resets on restart** |
| `/kick` semantics | POST `/kick` with `["user-001"]`, inspect online, stream, new connection, auth count, traffic | HTTP 200; existing stream dropped on next send; `/online` still `{"user-001":1}` immediately after; new TCP forwarding connection succeeded; auth count 1→2; traffic continued `64/64`. Source `KickMap` entry is deleted on first `LogTraffic` call | **One-shot stream termination, not a ban** |
| `/dump/streams` | GET while idle | `200 {"streams":[]}`; endpoint exists and is reachable with stats secret | **Exists; must not be exposed** |
| TLS CA trust | Client with wrong CA | Fatal `x509: certificate signed by unknown authority`; no connection | **Rejected** |
| TLS pin | Client `insecure: true` + `pinSHA256` | Correct pin connected (8 bytes echoed); wrong pin failed `no certificate matches the pinned hash` | **Pin enforced; see caveat §3** |
| Cert reload | Replace server cert/key files with pair signed by CA2, same server PID | New CA2-trusting client succeeded on same PID; CA1-trusting client then failed; source `LocalCertificateLoader` checks mtime per handshake | **Cert files hot-reload without restart** |
| Reload/restart | Source inspection + process restart | No `SIGHUP` handler (only `SIGINT`/`SIGTERM`); non-cert config changes require restart; restart resets `/traffic` and `/online` | **Restart required for config changes** |
| Update check | Source `app/cmd/root.go`, `app/cmd/server.go`, `app/internal/utils/update.go` | `--disable-update-check` and env `HYSTERIA_DISABLE_UPDATE_CHECK` exist; source default is **enabled** (`false`); server spawns updater goroutine unless disabled; updater does HTTPS GET `https://api.hy2.io/v1/update?cver=...&side=server` with 10 s timeout; advisory response only, no self-update | **Platform must explicitly disable** |
| mTLS on listener | Server `tls.clientCA` set; client with/without client cert | Client without cert failed; client with valid cert echoed 16 bytes; source sets `RequireAndVerifyClientCert` when `ClientCAs != nil` | **Supported and enforced** |

## 2. Key consequences for the architecture

1. **No `hysteria check` command exists in the pinned core.** Config validation occurs only when `hysteria server -c <file>` loads the config; invalid configs exit rc=1 with field errors before binding. The Phase 3 config-apply sequence (and related docs) must not promise a CLI check. A safe pre-apply validation mechanism remains an implementation decision (OQ-06): platform schema validation plus staged apply with startup health gate and automatic rollback; a separate validation strategy must not disturb live instances or expose public listeners. See `adr-validation-matrix.md` change log.
2. **Kick is not durable revocation.** `/kick` terminates currently active streams on the next traffic log and is consumed from `KickMap`; `/online` may still report the user online until QUIC disconnect, and a new connection is not blocked by core. Durable disable/revoke must be enforced by the auth callback (`ok:false`) and a state/credential check, with `/kick` used only to drop active streams. This matches the Phase 3 principle but sharpens `AUTH-07` wording.
3. **Counters are in-memory and restart-reset.** `/traffic` is a cumulative map since process start; restarting core yields `{}`. Agent accounting must detect reset/decrease conservatively and record a reset marker; no negative deltas and no invented bytes. WP5/WP6 validated this behavior.
4. **Auth callback identity is limited.** Core sends only `{addr, auth, tx}`; `addr` is core-observed `h.conn.RemoteAddr()`, not client-supplied JSON; there is no user-id or credential-version field. `h2mp-authd` must resolve the user from `auth`, use the observed `addr`, and cannot rely on core for device-limit identity beyond this peer address. The callback fires per QUIC connection, not per forwarded stream; quota/rate-limit checks at auth time therefore bound connections, while traffic accounting handles bytes.
5. **Stats API is plain HTTP with static exact `Authorization` secret.** `trafficStats.listen` must be loopback-only and always set a high-entropy non-empty secret; source comparison is not constant-time and an empty secret disables checks. `/dump/streams` and `/online` must never be exposed publicly. `/traffic` polling must never use `clear=true` for billing.
6. **TLS cert files hot-reload, config does not.** Cert rotation can replace cert/key files and new handshakes pick them up (mtime check); no SIGHUP reload exists. Changing listen/auth/stats/etc. requires a controlled restart with health gate and rollback. mTLS `tls.clientCA` is available for server listeners if needed for peers.
7. **Update check defaults enabled in source.** The WP2 help capture shows `(default true)` only because the harness exported `HYSTERIA_DISABLE_UPDATE_CHECK=1`. Source default is enabled. Every managed instance must pass `--disable-update-check` and/or set `HYSTERIA_DISABLE_UPDATE_CHECK=1` in its unit environment. `check-update` / `api.hy2.io` must not be used by the platform's update mechanism (which uses signed manifests per ADR-014).
8. **Version metadata requires release ldflags.** A plain source build reports `Version: Unknown`; production artifact verification/update logic must use official release builds or set version metadata, and must pin/verify the official artifact hash/signature.

## 3. Caveats and limitations

- **`pinSHA256` trust semantics:** the successful pin test used `insecure: true` because the pin callback is installed as `VerifyPeerCertificate` while `InsecureSkipVerify` is set. A pin-only profile without a trusted CA therefore requires `insecure: true` to avoid normal CA verification failing; that is a security trade-off (pin still enforced, hostname/CA validation bypassed except pin). Managed client profiles should prefer a trusted CA with `insecure: false`; pin-only profiles need explicit risk acceptance. Pin with CA and `insecure: false` was not separately tested.
- **Auth callback transport:** tests used HTTP loopback (`http://127.0.0.1:18080/auth`); core source supports `auth.http` with `insecure` flag, and the Phase 4 architecture requires `h2mp-authd` loopback HTTPS with `insecure: false`. Actual core trust of a private local CA on target distros was not executed here (OQ-08 remains open).
- **Update check:** only source inspection and help output were executed; no outbound request to `api.hy2.io` was made. The 10 s timeout and GET query shape are source-confirmed.
- **No ACME, firewall, systemd, port-hopping, obfuscation, client TUN, or public-network tests** were executed; they remain VM/integration test requirements.
- **Binary build:** built from an untagged-version export with Go 1.27.3; not a signed official release artifact. Production must use the official signed release manifest and verify SHA-256/signature.
- **One platform only:** Linux amd64 under WSL2; no arm64 or other distro test.

## 4. Follow-ups / gates

- Select and document the pre-apply config validation mechanism (OQ-06) before M3 completion; include startup failure parsing and rollback tests.
- Ensure generated core configs/units always set loopback stats listen, random stats secret, `auth.http.insecure: false` with loopback HTTPS trust strategy, and disable update check.
- Re-verify `/kick`/`/online` behavior with real disabled-user authd integration: denial at auth + kick of active streams within poll bound.
- Confirm client profile TLS policy: trusted CA default; pin-only policy requires explicit security decision.
- Re-run core compatibility tests against each additional supported official core version before claiming compatibility.
