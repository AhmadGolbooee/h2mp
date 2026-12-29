# 07 — Retention and Backup Re-Audit

**Area verdict: `NOT READY` (design mostly resolved; NEW-06 question + owner/legal gates; no runtime evidence)**  
**Evidence:** static inspection of Phase 0.5 doc 06/01 and actual `app/backup.go`, `scripts/pg-backup.sh`, retention code; no backup/restore/retention test executed. **NOT VERIFIED**.

## 1. Verified design resolutions

- **RET-01:** doc 06 §1/§4 resolves contradiction by choosing scrub **all** seven-day-scope support/temporary data from new backups (including in-window), removing §5.3 contradictory claim; specifies SQLite snapshot scrub inside `VACUUM INTO` snapshot before encryption, PostgreSQL logical backup scratch DB restore→scrub SQL→re-dump→encrypt, fail-closed `scrub_unavailable` unless explicit `--allow-unscrubbed`, restore post-purge. Actual `app/backup.go:148-183` and `scripts/pg-backup.sh` currently encrypt raw snapshot/dump without scrub; implementation required as specified.
- **RET-02:** doc 06 §1 honestly scopes guarantee: running-service deletion within 7d+1h; downtime data deleted on next startup (no false downtime guarantee); new backups omit all temp/support; WAL/base/PITR cannot be retroactively scrubbed, residual retention + mandatory post-restore purge + owner/legal OD-03.
- **RET-03:** DDL nullable `confirmation_token_hash`, `encrypted_secrets`, exact sweep fields/indexes; doc 06 §2 per-table deletion/scrub criteria; sensitive-op token hash/encrypted secrets cleared terminal/expiry; support message conversation guard; notification/outbox/idempotency retention fields/indexes.
- **RET-04:** explicit classification of `payment_receipts` metadata as retained financial/payment metadata, images never stored, owner/legal OD-12.
- **RET-05/06/07/08:** permanent idempotency per operation + support unique index; atomic conversation update/guard; exact sweep queries; legal/owner gates documented in owner-decisions.

## 2. Independent findings

### RET-01 / NEW-06 — HIGH partial (documentation ambiguity): token-consumed/retention field still phrased as question
- **Affected spec:** doc 06 §4.1 line 50 (`sensitive_operation_requests`: “`token_consumed_at` keep? token consumed timestamp security audit maybe keep? ... support text? no.”).
- **Evidence:** Normative backup scrub paragraph asks whether to retain `token_consumed_at`; no deterministic decision for that column vs audit metadata. Rest of token hash/encrypted secrets clearing is explicit.
- **Failure scenario:** Implementations differ whether `token_consumed_at` is preserved in backup/retention; audit/replay evidence may be missing or retained unexpectedly; normative doc not fully definitive.
- **Required next action:** State exact retained fields (`token_consumed_at` retained as security audit timestamp? or cleared?) and remove question; add backup/retention assertion.

### Operational feasibility observations (not new design blockers by themselves)

- Actual `scripts/pg-backup.sh` current `backup` command runs `pg_dump` directly then `h2mp-server pg-archive encrypt`; no `--scrub-dsn-file`, scratch DB create/drop, or scrub SQL. Doc 06 requires extending script; operator must supply DSN with CREATE DATABASE privilege/server; this is a real operational prerequisite and test requirement (owner OD-03), not yet implemented.
- Actual `app/backup.go` `CreateBackup` reads plaintext snapshot into memory and encrypts; doc 06 requires opening snapshot SQLite DB and scrubbing before read/encrypt; implementation must avoid live DB changes and ensure failed scrub fails backup closed.
- PostgreSQL WAL/PITR cannot be scrubbed; doc 06 honestly documents residual; restore maintenance must run before exposure; actual restore scripts lack H2MP startup maintenance hook yet (implementation).
- `sensitive_operation_requests.encrypted_secrets` cleared from backups means pending `withdrawal_request` after restore has no card secret; doc 06 says post-restore marks pending/challenge with cleared secrets failed/cancelled requiring customer resubmit; exact post-restore maintenance rule/audit must be implemented/tested (no financial effect; specified).
- `commerce_notifications` backup scrub clears all payloads; doc 06 says pending/failed with empty payload marked dead_letter/manual after restore; this can drop notification content but no financial effect; documented/test required.
- Retention support conversation guard uses sweep guard; if application fails to update conversation last_activity, guard prevents cascade deleting in-window messages; good. No runtime test.

## 3. Area conclusion

Retention/backup design is substantially corrected and honest about limits; one documentation ambiguity (NEW-06) and significant implementation/owner/legal evidence gaps remain. **NOT READY** overall due other HIGH issues and NEW-06.
