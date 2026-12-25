# `h2mp` CLI (M8)

The `h2mp` binary is a thin HTTP client over the same `/api/v1` services used by the REST API. It contains no duplicated business logic: all authorization, tenant scoping, validation, idempotency, audit, config generation/rollback, subscription token/eligibility logic and renderer calls happen in the control plane. The only local operations are:

- `init` — local-only first-run bootstrap using `server.Bootstrap` (SQLite/master key on the local host), requiring an interactive TTY or `--secret-fd <fd>` for one-time password delivery; never prints the one-time password to a non-TTY stdout.
- `version` / `help` — build info and usage.
- `subscription render --qr png|svg` — local QR rendering of the authenticated render response using `internal/clientconfig` (same renderer as the server; no external QR service).
- context/session file management under the user config directory.

## 1. Context and authentication

- Context file: `H2MP_CONFIG` or `<user-config-dir>/h2mp/config.json` (mode `0600`; existing files with group/other permissions are rejected on POSIX). Structure: `{"current_context":"default","contexts":{"<name>":{"url":"https://...","tenant_slug":"...","ca_file":"...","token_env":"H2MP_TOKEN","token_file":"...","session_file":"..."}}}`. Only references and non-secret metadata are stored; raw API keys, subscription tokens, passwords and session tokens never appear in the context file.
- Named contexts: `--context <name>` or `H2MP_CONTEXT`; default is `current_context` or `default`. Names are restricted to `[A-Za-z0-9._-]`.
- URL rules: HTTPS required for non-loopback hosts; plain HTTP allowed only for `localhost`, `127.0.0.1`, `::1`. URLs with credentials, query or fragment are rejected. TLS verification is always on; `--ca-file` adds a PEM CA bundle. There is no `--insecure`/skip-verify option.
- Bearer API key resolution: context `token_env` (default `H2MP_TOKEN`), then `H2MP_API_KEY`, then context `token_file` (POSIX mode must be `0600`). API keys are created via `h2mp apikey create` and supplied to the CLI through environment/file/fd, not stored in the context file.
- Session login: `h2mp auth login --url <url> --username <name> --password-env <VAR>|--password-fd <fd>|--password-stdin` (or interactive TTY prompt). The CLI posts to `/api/v1/auth/login`; if TOTP is required it reads the code from `--totp-env/--totp-fd/--totp-stdin` or TTY and posts `/api/v1/auth/totp/verify`. Session and CSRF cookie values are saved to the referenced session file (`<config-dir>/sessions/<context>.json`, mode `0600`). Unsafe methods send both cookies plus `X-CSRF-Token` and `Origin`. `auth logout` revokes the session and deletes the session file. `auth change-password` reads current/new passwords via `--current-env|--current-fd|--current-stdin` and `--new-env|--new-fd|--new-stdin` and updates the saved session cookies. `auth step-up --password-env <VAR> [--code-env <VAR>]` re-authenticates the current session for sensitive actions (restore/update; grant TTL 5 minutes by default, TOTP required when enabled).
- Secrets are never accepted in argv (no `--password`, `--token`, `--key` flags). Password/TOTP/user-credential secret input supports environment variables, file descriptors (`--*-fd`, read up to 4 KiB) or stdin/TTY. One-time output secrets (generated user credential, subscription token, API key, init one-time password) can be delivered to `--secret-fd <fd>`; the JSON/table output then redacts the secret and any occurrence in related fields (e.g. subscription `url_path`).

## 2. Global options and output

```
h2mp [global options] <command> [options]
  --context <name>       context name
  --output table|json    output format (default table; H2MP_OUTPUT)
  --config <path>        context file path (H2MP_CONFIG)
  --yes, -y              confirm destructive operations non-interactively
  --wait                 wait for enqueued operations to reach a terminal state
  --help, -h             help
```

- JSON output is pretty-printed JSON. Table output renders `{items:[...]}` lists as aligned columns (id/name/status/type first, then alphabetical) and other objects as sorted `key: value` lines. Non-JSON/raw outputs: `subscription render` writes the configuration bytes as-is; `--qr` writes PNG/SVG bytes.
- Destructive commands (`instance delete`, `config rollback/apply`, `user delete/rotate-credential/kick`, `subscription delete`, `operation cancel/retry`, `apikey rotate/revoke`, `profile delete`) require `--yes` in non-interactive mode; on a TTY they prompt `[y/N]`. `init` requires TTY confirmation unless `--secret-fd` is used.
- Exit codes (stable): `0` success; `1` request/runtime failure; `2` usage/validation/invalid query/confirmation required; `3` unauthenticated/forbidden; `4` not found; `5` conflict/precondition; `6` rate limited. API problem codes are printed on stderr as `error [code]: detail` without secrets or token-bearing paths.

## 3. Command tree (implemented in M8)

| Group | Subcommands / flags |
|---|---|
| `version [--json]` | Preserves M0 text/JSON output compatibility. |
| `help` / `--help` | Full usage including deferred scope. |
| `init` | `--db`, `--master-key`, `--tenant-slug`, `--tenant-name`, `--username`, `--display-name`, `--email`, `--instance-name`, `--secret-fd`. Local-only; refuses non-TTY stdout without `--secret-fd`; second init fails "already initialized". |
| `status` | `GET /api/v1/system/health`. |
| `doctor` | Redacted checks: context load, URL/TLS policy, auth method configured, `/system/health`, `/servers`; JSON/table result; exit 1 if any check fails. |
| `auth login\|logout\|me\|change-password\|step-up` | Session lifecycle and step-up re-authentication for sensitive operations as above. |
| `server list\|show\|health\|agent` | Read-only local server/agent views (`--id` for show/health/agent); `server add` explicitly deferred to M12. |
| `instance list\|create\|show\|delete\|start\|stop\|restart\|status` | List filters `--limit --cursor --sort --status --server-id --enabled`; create `--name --config-file` (JSON/YAML or `-` stdin) `[--server-id]`; delete requires `--yes` and is safe decommission (API 409 if running); actions support `--wait`. |
| `config show\|validate\|diff\|rollback\|apply` | `--instance`; validate/diff `--file --against active\|latest\|<gen>`; rollback/apply `--generation` + `--yes` `[--wait]`. |
| `user list\|show\|create\|update\|enable\|disable\|delete\|rotate-credential\|kick` | List filters; create `--username --profile-id [--display-name --status --policy-id --notes --tags --credential-kind --expires-at --password-env/-fd/-stdin --secret-fd]`; update requires `--version` (If-Match) and only sends explicitly set flags; rotate-credential supports `--secret-fd`; destructive ops require `--yes`. |
| `subscription list\|show\|create\|update\|delete\|rotate\|render` | List filters `--user-id --status --limit --cursor --sort`; create `--user-id [--formats csv --expires-at --secret-fd]`; update requires `--version`; rotate optional `--version --expires-at --clear-expires-at --secret-fd`; render `--id [--format uri\|clash\|singbox\|json\|xray\|singbox-full\|mihomo] [--qr png\|svg --qr-size N]`; delete requires `--yes`. |
| `operation list\|show\|cancel\|retry` | List filters `--status --type --target-id --limit --cursor --sort`; cancel/retry require `--yes`; retry supports `--wait`. |
| `audit list` | Filters `--actor-type --actor-id --action --resource-type --resource-id --outcome --from --to --limit --cursor`. |
| `apikey list\|show\|create\|rotate\|revoke` | Create `--name --scopes csv [--expires-at --secret-fd]`; rotate/revoke require `--yes`; rotate supports `--secret-fd`. |
| `profile list\|show\|create\|update\|delete` | Additive convenience for subscription profile setup: `--name --description --template-file --formats --instance-ids --default`; update requires `--version`. |

Deferred placeholders (exit 2 with an explicit "deferred/not implemented in M8" message, no fake endpoints): `cert`, `firewall`, `backup`, `update`, `job`, `notify`, `server add`. They belong to M10-M12.

## 4. Parity and security notes

- CLI workflows call the same API endpoints and therefore produce the same audit events and operation tasks as direct API clients; CLI integration tests assert subscription lifecycle audit entries and operation task listing through the CLI.
- CLI context/session files are written atomically with mode `0600` (verified on Linux); context file content is scanned in tests to ensure no password/token/session secret is stored.
- Secret canaries are scanned across stdout/stderr/logs/context files in tests; argv secrets are rejected by flag parsing and never echoed.
- CLI does not shell out or execute local commands; `init` is the only local database operation.
- `--wait` polls `/api/v1/operations/{id}` for up to 60 s and exits non-zero on timeout; operation terminal statuses are `succeeded|failed|cancelled|rolled_back|failed_rollback`.

## 5. Known limitations

- `subscription render` prints the rendered configuration (which necessarily contains the proxy credential) to stdout by design; it is not a one-time admin secret, but users should avoid piping it into logs. `--qr` outputs only the QR image.
- Interactive secret prompts are visible input (no terminal echo suppression dependency); prefer env/fd/stdin for automation.
- `--wait` polls rather than subscribing to events.
- `init` wraps the existing local bootstrap and does not start the server or configure systemd; installer/service setup remains M3/M11 tooling.
- CLI tests run in-process against a real local API handler plus the Linux cross-compiled `h2mp` binary smoke; a full separate subprocess argv/ps scan harness is not included beyond in-process argv rejection and canary scans.

## M11 CLI addendum (standalone release operations)

M11 removes the `backup`, `restore` and `update` placeholders and keeps the
remaining deferred placeholders explicit: `cert`, `firewall`, `job`, `notify`
(and `server add`). No generated SDK work (M9 CLI parity F-14 remains deferred).
M13 adds `auth step-up`; sensitive restore/update API routes require a valid
step-up grant, so run `h2mp auth step-up` (or the restore workflow's
re-authentication prompt in the UI) before those operations.

| Group | Subcommands / flags |
|---|---|
| `backup list\|show\|create\|verify\|preview\|restore\|delete\|restore-history` | API-backed control-plane backups. `--recovery-key-env <VAR>` / `--recovery-key-fd <fd>` / `--recovery-key-stdin` (never argv); `create` requires a recovery key for a manual encrypted archive; `verify`/`preview` accept optional key and return redacted verification/compatibility results; `restore --confirm "RESTORE <id>"` requires a recent step-up grant (run `auth step-up` first) and restores into an isolated workspace (`live_cutover=false`, never overwrites live DB); `delete` requires `--yes` confirmation. |
| `restore --backup <archive> --db <path> [--master-key <path>]` | Local break-glass offline restore-to-DB (root/Linux). Requires `--yes` confirmation, refuses while H2MP fixed services or agent socket are active, decrypts with recovery key via env/fd/stdin or master key for automated archives, verifies archive/SQLite integrity/schema, preserves old DB as `<db>.pre-restore-<UTC>`, writes atomic `0600`. Never used by API preview/verify/isolated-restore paths. |
| `update verify --bundle <dir> --public-key <pub>` | Non-root signature/manifest/layout/Core-pin verification via `internal/install.VerifyBundle`; prints version/commit/hashes/artifact count or exits 1. |
| `update status` | Authenticated `/api/v1/system/info` summary: installed version, build, schema version, deployment mode. |
| `update apply` | Explicitly reports that privileged upgrades are performed with `sudo h2mp-helper upgrade --bundle ... --public-key ...`; never attempts unprivileged host mutation. |

`h2mp-helper` (root) adds `install --bundle --public-key [--secret-fd N]
[--json]` (legacy M3 directory install slice without `--bundle` preserved),
`upgrade --bundle --public-key [--json]` and explicit
`upgrade --rollback --backup <archive> --snapshot-dir <dir> --confirm`,
`uninstall [--purge-config --purge-data --remove-users --confirm-purge] [--json]`,
and `doctor [--json]`. All secret inputs/outputs follow the same env/fd/stdin/
secret-fd rules; no secret is accepted in argv or printed to stdout/logs.
