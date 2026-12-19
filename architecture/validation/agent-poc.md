# Phase 4 — Agent Protocol PoC Validation (WP3)

- **Status:** COMPLETE (2026-12-19). Isolated protocol PoC executed on loopback; no production deployment and no CP/Agent implementation exists.
- **PoC source:** `validation-poc/wp3_agent/agent_poc.py` (Python 3.12.10 standard library TLS server/client + OpenSSL 3.0.16 generated certificates). **Production implementation must be Go**; this PoC validates protocol semantics, not Go code.
- **Evidence:** `validation-poc/results/wp3_agent_results.json`, `validation-poc/results/wp3_run.log`; all 14 summary assertions in the JSON are `true`.
- **Environment:** Windows host loopback (`127.0.0.1`, ephemeral port), throwaway keys/certs under OS temp, separate Server CA and Agent CA.

## 1. PoC protocol model

| Aspect | PoC implementation | Phase 3 protocol baseline |
|---|---|---|
| Transport | HTTPS over TLS 1.2/1.3 loopback; `CERT_OPTIONAL` on the listening socket, `/v1/agent/*` handler rejects requests without a valid Agent-CA certificate | Outbound mTLS HTTPS long-poll; Mode A same schema over Unix socket with peer credentials |
| Server identity | Server cert SAN `DNS:localhost, IP:127.0.0.1` signed by separate Server CA; agent clients verify server CA | CP certificate verified against pinned CA bundle / expected identity |
| Agent identity | Client certificate CN → `agent_id`; request header cannot override | Certificate bound to `agent_id` + `server_id` |
| Request integrity | ECDSA P-256 signature over canonical `METHOD\nPATH\nTIMESTAMP\nNONCE\nbody_sha256`; timestamp skew window 60 s; nonce replay TTL 120 s | TLS + request ID/timestamp/signature defense-in-depth (baseline says ±5 min; PoC used 60 s) |
| Enrollment | One-time token bound to an agent; CSR signed by Agent CA; token consumed atomically on success | One-time token + CSR; short-lived client cert |
| Delivery | Long-poll JSON endpoint with wait timeout and wakeup on enqueue; attempts increment before ack; ack dedupe/conflict checks | At-least-once delivery, effectively-once execution, leases, per-agent queue |

## 2. Executed tests and observed results

### 2.1 Enrollment

| Test | Observed | Verdict |
|---|---|---|
| Valid one-time token + valid CSR | HTTP 200; `agent_id` returned (`agent-bb0fa6a46f6d`); PEM certificate returned; no private key in response | Passed |
| Reuse of consumed token | HTTP 409 `token_already_used` | Passed |
| Unknown token | HTTP 401 `invalid_token` | Passed |
| Expired token | HTTP 401 `token_expired` | Passed |
| Malformed CSR on fresh valid token | HTTP 400 `csr_rejected`; token remained reusable for a subsequent valid CSR | Passed |
| Consumed token + malformed CSR | HTTP 409 `token_already_used` (token-state check precedes CSR parsing) | Passed |

### 2.2 mTLS and identity isolation

| Test | Observed | Verdict |
|---|---|---|
| No client certificate to `/v1/agent/*` | HTTP 401 `client_certificate_required` | Passed |
| Certificate signed by rogue CA | TLS handshake failed (`RemoteDisconnected`) | Passed |
| Client trusting wrong server CA | TLS failure `SSLCertVerificationError` (`unable to get local issuer certificate`) | Passed |
| Spoofed identity header (`X-H2MP-Agent-Id` differs from cert CN) | HTTP 403 `identity_mismatch` | Passed |
| Agent A polls with query `agent_id` = Agent B | HTTP 200 with empty queue; Agent B's command was not visible | Passed |

### 2.3 Signed requests / replay

| Test | Observed | Verdict |
|---|---|---|
| Valid signed request | HTTP 200 | Passed |
| Replay same nonce | HTTP 409 `nonce_replayed` | Passed |
| Timestamp 1 h stale | HTTP 401 `stale_or_future_timestamp` | Passed |
| Tampered body after signing | HTTP 401 `invalid_signature` | Passed |
| Missing signature headers | HTTP 401 `missing_signature_headers` | Passed |
| Agent A acks Agent B's command | HTTP 404 `command_not_found` | Passed |

### 2.4 Long-poll, delivery, dedupe, crash recovery

| Test | Observed | Verdict |
|---|---|---|
| Empty poll with wait=1.0 s | HTTP 200, empty `commands`, elapsed **1.054 s** | Passed |
| Held poll wait=2.0 s, command enqueued after 0.4 s | Delivered command `cmd-000002` attempt 1 at elapsed **0.401 s** | Passed |
| Poll again before ack | Same command redelivered attempt 2 | Passed |
| Agent handles then acks | Ack response `{"ok":true,"duplicate":false}`; later poll empty | Passed |
| Duplicate ack with same result | HTTP 200 `{"ok":true,"duplicate":true}` | Passed |
| Conflicting ack for same command | HTTP 409 `conflicting_ack` | Passed |
| Stale duplicate delivered to Agent after execution | Skipped twice with reason `duplicate_already_processed`; total executions **1** | Passed |
| Simulated crash after execute before ack | Persisted `executed_unacked`; after restart redelivered attempt 2; Agent re-acked without re-execution; crash command execution count **1** | Passed |
| Aborted long-poll (client closes after 0.2 s) | Server handled closed connection; command enqueued afterwards delivered on next poll attempt 2 and acked | Passed |

### 2.5 Certificate rotation and revocation

| Test | Observed | Verdict |
|---|---|---|
| Initial poll with current cert | HTTP 200 | Passed |
| Rotate to new key/cert | HTTP 200; new cert returned | Passed |
| Old cert on a new connection after rotation | HTTP 403 `certificate_rotated_or_revoked` | Passed |
| Existing keep-alive connection presenting old cert after rotation | HTTP 403 on next request (enforced per request from peer cert fingerprint, not only TLS handshake) | Passed |
| New cert on a fresh connection | HTTP 200 | Passed |
| Admin revoke with wrong admin token | HTTP 401 `admin_auth_required` | Passed |
| Admin revoke with valid token | HTTP 200 `{ok:true, revoked:true}` | Passed |
| In-flight long-poll when revocation occurs | Returned HTTP 403 `agent_revoked` after **0.465 s** (woken/rejected) | Passed |
| Next request after revocation | HTTP 403 `agent_revoked` | Passed |

## 3. Findings and implications

1. **Core protocol model is viable.** Outbound mTLS, one-time enrollment, signed requests with replay rejection, per-agent queue isolation, long-poll timeout/wakeup, at-least-once redelivery, ack idempotency/conflict rejection, and crash-safe executed-unacked recovery behaved as designed.
2. **Revocation must be enforced per request (or with a very short cache).** The PoC rejected both new connections and an existing keep-alive connection immediately because it checked the peer certificate fingerprint/revocation on every request. The Phase 3 baseline allows a DB check per request or a cache with TTL ≤30 s; implementation must choose and test the bound (OQ-24). In-flight long-polls must be woken/terminated on revocation (observed 0.465 s in-process); with multiple CP replicas this requires DB/notification coordination.
3. **Rotation overlap is a policy choice.** The PoC revoked the old certificate immediately on rotation (no overlap). The Phase 3 baseline allows an overlap window (≤24 h) for the old cert. Implementation must implement and test both states explicitly; the secure PoC variant is the documented default recommendation unless a concrete operational need for overlap is accepted.
4. **Token consumption ordering.** Token state was checked before CSR parsing (consumed token returns 409 even with bad CSR); an unused token was not consumed by a bad CSR. Production must atomically consume only on successful enrollment while making reuse and malformed requests reject without leaking token state.
5. **Replay defense needs both timestamp and uniqueness.** Nonce replay rejection and body signature tamper detection worked; nonce storage must be bounded (TTL) and persistent across CP restarts or backed by request-ID dedupe per baseline. The PoC's ECDSA nonce signature is stronger than the baseline's optional request-ID scheme; Go implementation should retain signed requests or an equivalent request-integrity mechanism.
6. **Long-poll overhead/limits.** Timings (1.054 s wait for 1.0 s; 0.401 s wake for 0.4 s enqueue) are loopback measurements only; proxy/load-balancer behavior, concurrent polls per agent, and worker limits remain open (OQ-23).

## 4. Limitations

- Python PoC, not the production Go Agent/CP; no Go TLS stack, HTTP/2 proxy, load balancer, clock-skew, or multi-replica tests.
- No persistent database; command state and nonce cache were in-process/temp files; crash simulation was an Agent-side WAL marker in the PoC, not a process kill during CP transaction.
- Enrollment tests used self-generated token and CSR; bootstrap CA pinning, admin approval, certificate expiry/not-after checks, and multi-tenant binding are not implemented.
- Admin revoke endpoint in PoC used a static admin token; production admin auth/RBAC/step-up is not implemented or tested.
- Loopback only; no real NAT/firewall/egress proxy behavior; only one sequential agent identity rotation flow.
- Timestamp skew window was 60 s in the PoC; baseline says ±5 min. Implementation must use the documented value and test boundary.

## 5. Implementation gates derived from WP3

- Go integration tests for the same matrix (mTLS, enrollment atomicity, signature/replay, per-agent isolation, long-poll wakeup/timeout, redelivery/dedupe, revocation on keep-alive, rotation overlap policy).
- Durable nonce/request-ID replay store with bounded retention and multi-replica behavior.
- Revocation propagation to in-flight long-polls across replicas; cache TTL decision (OQ-24).
- Certificate lifecycle: short-lived issuance, renewal before expiry, revoked-certificate behavior, key file mode 0600 (not validated here).
- Proxy/load-balancer long-poll tests and per-agent concurrency limits (OQ-23).
