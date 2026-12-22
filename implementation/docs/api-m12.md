# M12 Control Plane API Additions

All routes are additive under `/api/v1`; the generated `/api/v1/openapi.json`
is versioned `1.0.0-m12` and includes `CreateRemoteServerRequest`,
`EnrollmentTokenRequest`, `EnrollmentTokenResponse` and `RevokeServerRequest`
schemas. Authentication/RBAC/CSRF/idempotency conventions are unchanged.

| Method and path | Permission | Behavior |
|---|---|---|
| `GET /api/v1/servers` | `server:read` | Lists local and remote nodes in the caller's tenant. Remote nodes with stale heartbeats report `offline`, not healthy. |
| `POST /api/v1/servers` | `server:write` | Creates a pending `kind=remote` node (`name`, optional `location`, `tags`). |
| `GET /api/v1/servers/{id}` | `server:read` | Tenant-scoped node detail; cross-tenant IDs return 404. |
| `GET /api/v1/servers/{id}/health` | `server:read` | Honest connectivity status, Agent metadata and instance counts. |
| `GET /api/v1/servers/{id}/agent` | `server:read` | Registered Agent identity/capabilities; 404 if not enrolled. No secrets. |
| `POST /api/v1/servers/{id}/enrollment-tokens` | `enrollment:create` | Creates a single-use CSPRNG token (`ttl_seconds` 60–86400, default 900). Returns plaintext **once** with `Cache-Control: no-store`; stored as keyed hash only. |
| `POST /api/v1/servers/{id}/agent/revoke` | `server:write` | Revokes all Agent credentials for the node and marks it revoked; audit/accounting/history retained. |
| `DELETE /api/v1/servers/{id}` | `server:delete` | Decommissions a remote node (revokes credentials and records `decommissioned_at`); does not delete history. |
| `GET /api/v1/servers/{id}/operations` | `server:read` | Server-scoped operation history (`limit` 1–200). |

## Remote Agent protocol additions

`agentremote.Gateway` exposes `/agent/v1` over the separately configured mTLS
listener (`--agent-listen`, `--agent-ca-dir`):

- `POST /agent/v1/enroll` — one-way TLS + one-time token + CSR; returns
  `AgentID`, `ServerID`, `CertificatePEM`, `CABundlePEM`, expiry and runtime
  polling limits. This is the only unauthenticated-by-client-cert endpoint.
- `POST /agent/v1/heartbeat` — mTLS; bootstraps/refreshes Agent status.
- `POST /agent/v1/channel/poll` — bounded long-poll for typed assignments.
- `POST /agent/v1/operations/{task_id}/ack` and `/result` — idempotent lease
  acknowledgements/results.
- `POST /agent/v1/usage` — idempotent transactional usage batch upload.
- `GET /agent/v1/desired-state/{instance_id}` — Agent's own server-scoped
  desired config/certificate envelope.
- `GET /agent/v1/accounting/targets` — Agent's own server-scoped stats targets.
- `GET /agent/v1/authd/state` — Agent's own server-scoped signed offline policy
  state.
- `POST /agent/v1/credentials/rotate` — mTLS + CSR replacement certificate with
  bounded overlap.

All non-enroll endpoints require `X-H2MP-Agent-Id`, `X-H2MP-Request-Id`,
`X-H2MP-Timestamp` (±5 min), strict bounded JSON and per-Agent replay checks.
Agent certificate revocation is checked on every request.
