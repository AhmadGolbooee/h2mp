# M3 Helper Protocol and System Operations

Status: M3 foundation implemented. `h2mp-helper` is the only root service in this
milestone; `h2mp-server` remains unprivileged and does not perform host
mutations. M4+ Agent/operations functionality is not implemented.

## 1. Boundary

- Root process: `h2mp-helper` (systemd `h2mp-helper.service`).
- Unprivileged peer: `h2mp-server`/future Agent UID/GID; peer identity is read
  with `SO_PEERCRED`.
- Transport: Unix stream socket, default `/run/h2mp/helper.sock`; socket dir
  root-owned `0750`, socket `0600` or group-restricted `0660`.
- No shell, no `sh -c`, no arbitrary executable/path/URL/unit/argv. Fixed binary
  paths: `/usr/bin/systemctl` and `/usr/sbin/nft`.
- Helper mutations fail closed if the helper is unavailable; the server never
  falls back to root, shell, or direct host mutation.

## 2. Frame protocol

One UTF-8 JSON object per newline-delimited frame, size bounded by
`--max-frame` (default 256 KiB). Validation is closed:
- invalid UTF-8, empty frame, invalid JSON -> `bad_frame`/`bad_json`;
- duplicate object keys, nesting deeper than 8, trailing data -> rejected;
- top level must contain exactly `id`, `op`, `params`;
- `id` matches `[A-Za-z0-9_-]{1,64}`;
- `params` must be an object and unknown fields are rejected by typed decoding;
- unknown operations -> `unknown_op`;
- oversized frames/content -> `frame_too_large`;
- responses are `{id?, ok, result|error}` with a closed error code and no
  stack traces, filesystem paths, request contents, or secrets.

Closed error codes: `bad_frame`, `frame_too_large`, `bad_json`, `bad_request`,
`unknown_op`, `invalid_params`, `permission_denied`, `not_found`, `timeout`,
`unavailable`, `operation_failed`, `internal_error`.

## 3. Operations

| Operation | Params | Result / behavior |
|---|---|---|
| `ping` | `{}` | `{pong:true, protocol:1, helper_version}` |
| `status.get` | `{instance}` | helper readiness and instance identifier |
| `config.write` | `{path, content, sha256}` | fixed `instances/<safe-instance>.{yaml,yml,json}`, mode `0640`, digest-verified atomic write |
| `cert.write` | `{path, content, sha256}` | fixed `certs/<safe-instance>.{crt,pem}` mode `0640`; `.key` mode `0600` |
| `service.start/stop/restart/reload/status` | `{instance}` | derived `h2mp-instance@<instance>.service`; fixed absolute `systemctl`; timeout; post-action state verification |
| `firewall.snapshot` | `{}` | snapshot of `inet h2mp` only; root-only snapshot file |
| `firewall.plan` | `{rules}` | compile typed H2MP table rules; no mutation |
| `firewall.apply` | `{rules}` | auto-snapshot, atomic `nft -f`, verify, rollback on failure |
| `firewall.rollback` | `{snapshot_id}` | restore only the H2MP table snapshot |
| `diagnostics.read` | `{topic:"helper"}` | bounded helper limits/version; no free-form file read |

Instance IDs are lowercase alphanumeric/hyphen, max 32 chars. Units are derived,
never accepted from callers. File paths are exactly two allowlisted components;
NUL, backslash, absolute paths, `..`, symlinks, and non-regular targets are
rejected. Writes use a root dir-fd, `O_NOFOLLOW`, `O_CREAT|O_EXCL` temp file,
`fsync`, `renameat`, fixed mode/group, and post-write verification.

## 4. Firewall typed model

`rules` contains up to 16 base chains in `inet h2mp`:
- `name` lowercase safe name;
- `type` `filter|nat`;
- `hook` `input|forward|output|prerouting|postrouting` with type/hook consistency;
- `priority` `-400..400`;
- `policy` `accept|drop`;
- at most 128 rules per chain: `protocol` `tcp|udp`, destination port `1..65535`,
  optional source/destination CIDR, action `accept|drop|dnat`; DNAT only in
  `nat/prerouting` and only to loopback (`127/8`/`::1`) targets.

Only `inet h2mp` is deleted/created; no global flush, other table names, includes,
or resolver changes are representable. Snapshots store only the H2MP table
content (or absence), are root-owned `0600`, and rollback is table-only.
Unrelated IPv4/IPv6 tables are never touched.

## 5. Limits and lifecycle

- max frame/content, max concurrent connections, max requests per connection,
  per-frame read timeout, fixed privileged command timeout;
- one request at a time per connection; request IDs; malformed frames do not
  terminate the helper;
- stale socket is replaced only after a live-connect check; socket is removed
  on graceful stop only if it is still the same inode;
- normal startup fails closed if not root, paths are insecure, or fixed
  systemctl/nft binaries are unavailable.

## 6. Install slice

Embedded, root-owned `0644` unit templates:
`h2mp-helper.service`, `h2mp-server.service`, `h2mp-instance@.service`.
`h2mp-helper install` creates fixed directories (`/etc/h2mp`, instance/cert
dirs `0700`, state `0700`, runtime `0750`) and optionally fixed service users
`h2mp`/`h2mp-agent`. Full installer/update/uninstall and distro matrix remain
M11/G-B17/G-D03, not M3.

## 7. Limitations / deferred

- M3 validates Ubuntu 24.04/WSL2 root systemd 255 + nftables 1.0.9 only; Debian/
  RHEL/ARM distro matrix remains future.
- Full firewall feature/API integration is M10; this is the dedicated-table
  foundation.
- Full installer/update, Agent, Hysteria core, authd, backup and M4+ operations
  are not implemented in M3.
- No secrets are accepted or stored by M3 file operations other than caller-
  provided config/cert/key content under fixed paths; callers must not put
  secrets in logs/errors (helper never logs content).