# Phase 4 — Privileged Helper PoC Validation (WP4)

- **Status:** COMPLETE (2026-12-19) **with explicitly documented limitations** — the PoC ran as an unprivileged user and could not exercise real root systemd/nftables/ownership operations.
- **PoC source:** `validation-poc/wp4_helper/helper_poc.py`, executed under WSL2 Ubuntu 24.04 Python 3.12 as uid/euid/gid/egid **1000**.
- **Evidence:** `validation-poc/results/wp4_helper_results.json`, `validation-poc/results/wp4_run.log`.
- **Scope:** Unix-socket typed RPC helper, socket/file permissions, `SO_PEERCRED` authorization, strict request validation, allowlists, no shell, safe errors, malformed-frame robustness, concurrency.
- **Not executed:** real root service reload, real `systemctl`, real `nftables` snapshot/apply/rollback, root-owned installation/ownership, second OS user cross-UID connection.

## 1. Results summary

| Area | Test executed | Observed | Verdict |
|---|---|---|---|
| Socket permissions | Filesystem stat after helper start | Socket mode `0o600`, uid 1000; parent dir mode `0o700`, uid 1000; Unix socket; not group/world accessible; socket removed after stop | **Passed (unprivileged context)** |
| Peer credentials | `SO_PEERCRED` struct `(pid,uid,gid)` on accepted connection | Peer record `pid=402, uid=1000, gid=1000, allowed=true` for configured allowed UID/GID; same caller rejected `permission_denied` when configured allowed uid=0 or wrong gid; peer log `allowed:false` | **Enforcement logic passed; real cross-user connection not tested** |
| Valid typed RPC | `ping`, `status.get`, `service.reload` | `ping` ok protocol 1; `status.get` returned instance `node-1` state `ready`; `service.reload` dry-run returned `validated:true, executed:false, argv_plan:["/usr/bin/systemctl","reload","h2mp-instance@node-1.service"]` with reason unprivileged PoC | **Passed (dry-run only)** |
| Unknown/unsafe ops | `exec`, `shell.run` | Both rejected `unknown_op` "operation not allowed" | **Passed** |
| Strict request schema | 25 negative validation cases | See §2; all rejected with closed-set error codes (`unknown_op`, `bad_request`, `invalid_params`, `frame_too_large`) | **Passed** |
| Malformed frames | Empty line, garbage, invalid UTF-8, duplicate key, top-level array, deep nesting, oversized 5000-byte frame, no-newline oversized frame, partial frame + disconnect | Empty line `bad_frame`; garbage/invalid UTF-8/duplicate key/deep nesting `bad_json`/`bad_frame` as applicable; top-level array `bad_request`; oversized `frame_too_large`; after partial disconnect a later `ping` still succeeded (server survived) | **Passed** |
| File allowlist | Write `instances/node-1.yaml`, `certs/node-1.crt`, overwrite; symlink target; symlink directory | Valid writes succeeded with disk content and SHA-256 matching; overwrite updated content; symlink target rejected `target is not a regular file` and outside file untouched; symlinked `certs` dir rejected `allowlisted directory is not a safe directory`, no outside file created | **Passed** |
| No shell | AST scan of PoC source for shell-related imports/calls; actual invocations | `shell_related_imports_or_calls_in_poc_source: []`; `actual_systemctl_invoked: false`; exec/shell ops rejected | **Passed (static + behavior)** |
| Concurrency | 8 concurrent pings | 8/8 ok | **Passed** |
| Safe errors | Error code audit over all responses | Observed codes `bad_frame, bad_json, bad_request, frame_too_large, invalid_params, unknown_op`; no unknown codes; no leak markers (no traceback or filesystem path) | **Passed** |

## 2. Validation coverage detail

Rejected inputs (`invalid_params` unless noted):

- **Request envelope:** extra top-level field, missing `params` (`bad_request`); numeric `id` (`bad_request` invalid request id); `id` with bad characters (`bad_request`); non-object `params`; extra params for `ping` ("ping takes no params").
- **Instance identifier:** path traversal, shell metacharacters/injection, boolean type, over-length value → all `invalid_params` "invalid instance identifier".
- **Service unit allowlist:** non-allowlisted `ssh.service`; unit injection; cross-instance unit → `invalid_params` "unit not in helper allowlist for this instance". Extra argv keys rejected ("service.reload requires exactly instance and unit").
- **Config write:** extra field; malformed digest format; digest/content mismatch; path traversal; absolute path; wrong extension; NUL in path; backslash in path → rejected (`invalid_params`); oversized content → `frame_too_large` "request frame exceeds limit".
- **Unknown operations:** `exec`, `shell.run` → `unknown_op`.

The PoC uses a closed error set (`bad_frame`, `bad_json`, `bad_request`, `frame_too_large`, `invalid_params`, `unknown_op`, `permission_denied`, `internal_error`) and generic messages.

## 3. Findings and architecture impact

1. **Typed RPC + peercred boundary is viable at the protocol/validation level.** The helper rejects unknown ops, extra fields, malformed JSON/frames, path traversal, symlinks, and injection-like input; it never invokes a shell in tested paths.
2. **Path confinement matters twice.** It is not enough to validate the path string: both the final target symlink and a symlinked allowlisted parent directory were rejected. Production helper must use `openat2(RESOLVE_BENEATH|NO_SYMLINKS|NO_XDEV)` or equivalent `O_NOFOLLOW` directory-fd operations, atomic temp+rename, fixed owner/mode, and verify the directory is owned by root with expected mode. The PoC checked the directory itself; full root-owned directory chain validation was not exercised.
3. **`SO_PEERCRED` must be checked on the accepted connection, not trusted from the client.** The PoC read pid/uid/gid from the kernel and rejected a mismatched configured policy. Production should restrict socket directory and socket mode as defense-in-depth, but treat peercred as the authorization source. A second OS user test remains required.
4. **Root-only operations are still unvalidated.** `service.reload` returned only the allowlisted argv plan; real `systemctl` execution, failure handling, timeouts, and nftables snapshot/apply/rollback in the root-owned `inet h2mp` table remain **not executed**. The same applies to privileged file ownership/mode enforcement (`0600` keys, `0640` configs) and world-writable posture checks.
5. **Error hygiene is achievable and should be regression-tested.** Closed-set codes and generic messages prevented path/traceback leakage in the PoC.

## 4. Limitations (must be carried into readiness)

- Executed as uid 1000 without root or passwordless sudo; no real root helper service or systemd hardening review.
- No `nft`/`iptables` in WSL; firewall plan/apply/rollback and preservation of unrelated NAT rules (security findings FLM-04, EVO-02) are **not validated**.
- `SO_PEERCRED` rejection was tested by changing configured allowed UID/GID, not by connecting from a second OS user.
- Socket/file modes were verified on a WSL filesystem; Windows `chmod` does not enforce POSIX modes (relevant for WP8). Installation into root-owned `/run/h2mp`, `/etc/h2mp`, `/var/lib/h2mp` with fixed ownership is a production packaging step and remains unvalidated.
- The PoC is Python; production helper must be Go with the same semantics, race/fuzz tests, and systemd sandboxing.
- No rate limiting or timeout tests beyond frame size and concurrency; no binary update swap, diagnostics read, or backup operation was implemented.

## 5. Implementation gates

- Root-level VM integration for helper: `systemctl`, `nft -f` atomic transaction/snapshot/rollback on `inet h2mp`, unrelated-rule preservation (IPv4+IPv6), binary swap verification, ownership/mode checks, service user isolation, `systemd-analyze security`.
- Cross-user `SO_PEERCRED` test with real UID/GID separation and socket parent directory permissions.
- Go implementation fuzz tests for frame parsing and all operation schemas; no `os/exec` shell; fixed absolute binary paths and argv arrays only.
- Verify file write modes (`0600` key, `0640` config, atomic rename), directory ownership chain, `openat2` availability and fallback on supported distros.
- Rate/time limits, request size limits, concurrency behavior, and audit logging to local journald.
