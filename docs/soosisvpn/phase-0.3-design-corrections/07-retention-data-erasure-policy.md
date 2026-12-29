# 07 — Final Retention and Data-Erasure Policy (Seven-Day Temporary/Support Data) — HISTORICAL / WITHDRAWN

> **Phase 0.7 WITHDRAWAL NOTE (authoritative):** This document is **historical only and withdrawn**. The seven-day retention policy described below was an assistant misunderstanding, was **never owner-approved**, and is **not a project requirement**. No retention period, automatic deletion, sweep, backup scrub, or post-restore purge is imposed. Financial, security and audit records are retained; receipt/support attachment architecture is unchanged. Non-financial retention/deletion is unresolved owner/legal decision `OD-14` (see `../phase-0.7-final-design-remediation/10-owner-decisions-and-unresolved-items.md` and `13-retention-policy-correction.md`). Any clause in this document requiring deletion/scrub/purge has no normative effect.

> **Phase 0.5 authority note (retention portions withdrawn by Phase 0.7):** Superseded/amended by `docs/soosisvpn/phase-0.5-design-remediation/06-retention-and-backup-remediation.md` for the historical seven-day scope; that policy is itself withdrawn by Phase 0.7. Phase 0.7 prevails on all conflicts.

**Status:** Historical/withdrawn (never owner-approved). Not implemented, not tested, not runtime verified.

## 1. Scope and authority

**WITHDRAWN:** The statement formerly here claiming an owner-approved seven-day retention policy is retracted. The seven-day policy was introduced by assistant misunderstanding, was never approved by the owner, and is not normative. No retention period or deletion rule is imposed by this document.

### 1.1 Applies to (maximum seven days from retention start)

| Data | Retention start | Action at expiry |
|---|---|---|
| `support_messages` text/content/metadata | `created_at` of each message | Hard-delete row/content, including text, Telegram File ID, admin/telegram message IDs; no H2MP file storage exists |
| `support_conversations` metadata | `last_activity_at` or `closed_at`/`created_at` whichever is latest; max seven days after last activity/closure | Auto-close if still open and delete conversation row/metadata after messages expired; see §3 |
| Support attachment metadata/temporary references (`telegram_file_id`, message IDs, file references in support messages) | `created_at` of associated message/record | Hard-delete with message; never copy attachment into H2MP permanent storage |
| `processed_telegram_updates` | `created_at` | Hard-delete after seven days (dedupe/replay of financial effects remains protected by permanent commerce idempotency/business keys) |
| Temporary operational records: transient retry attempts, resolved notification payloads, completed/succeeded external-effect payload/attempt rows (not unresolved/dead-letter), temporary confirmation tokens/challenges after expiry/consumption where no financial record dependency | record `created_at` or resolution/expiry time | Delete/purge nonessential content/rows within seven days; retain minimal financial/security audit metadata per §4 |
| Other nonessential temporary data/caches, bot non-authoritative local state, temporary attachment references | created/updated timestamp | Purge within seven days or on restart/restore; never required for financial integrity |

### 1.2 Does NOT apply (retain according to financial/security requirements; not seven-day deleted)

- User accounts (`users`, `telegram_customers` account identity/status/profile needed for operation; minimal PII retention/erasure of closed accounts is jurisdiction/owner-legal decision, see §8).
- Subscriptions and subscription history required for operation, credentials, delivery stats/audit as required.
- Orders, order snapshots/settlements/fulfillments, payments, payment receipt records/metadata (all replacement submissions), overpayment cases, refunds, withdrawals.
- Financial ledger entries/wallet movements/wallets/rewards/commissions/debt/reversals; never delete/modify ledger.
- Essential security/financial audit records (`audit_events` and append-only audit chain; existing audit retention/retention configuration applies, not seven-day temporary deletion).
- Data required to preserve financial integrity, prevent replay/duplicate financial effects (permanent financial idempotency keys/business unique constraints, settlement/payment/receipt/withdrawal/refund records).
- Unresolved/failed/dead-letter external-effect rows and unresolved sensitive-operation/confirmation records required for financial/reconciliation/security correctness (retain until resolved; then purge nonessential payload/attempts within seven days, retain minimal audit/tombstone).
- Receipt images: never in H2MP permanent storage (remain in configured private Telegram admin group); associated payment/receipt metadata retained as financial/payment record per owner decision.
- Legal/jurisdiction-dependent records: do not invent a legal period; mark as requiring owner/legal determination (§8).

## 2. Retention clock, schedule and enforcement

- All timestamps UTC. For each temporary/support record `retention_expires_at = retention_start + 7 days` (exactly 168 hours); retention start is `created_at` unless specified above (support conversation `last_activity_at/closed_at`; resolved operational row resolution time; challenge expiry time).
- Deletion sweep runs at least hourly (`retention_sweep` scheduled job/ticker; configurable interval ≤ 1 hour) plus on H2MP startup and **immediately after restore** before panel/bot access. Bounded batch per tick with continuation until due rows cleared; records must be deleted no later than `retention_expires_at + maximum sweep interval` (normative maximum 1 hour; acceptance test verifies).
- Deletion uses hard delete of nonessential content/rows (not soft-delete flags that retain PII), in tenant-scoped transactions, with safe SQL parameterization; no H2MP file blobs for support/receipts exist to delete (if future storage introduced, deletion must unlink securely and update design).
- Retention sweep is idempotent/resumable; crash mid-sweep continues; concurrency with new message/confirm uses locks/transactions; new record never deleted before its own 7-day expiry.
- Essential audit metadata: record one minimal audit event per purge batch/resource category with counts/timestamps/actor `system` and no support text/PII/file IDs/card numbers/tokens; avoid per-message content audit. Existing audit chain/append-only/retention configuration unchanged; audit events are essential security records and not subject to seven-day temporary deletion unless owner/legal config explicitly defines (not invented here).

## 3. Open support conversations behavior

- Every support message expires/deletes exactly seven days after its own `created_at`, regardless of conversation open/closed status.
- Conversation `last_activity_at` updates on each new customer/admin message. Conversation metadata `retention_expires_at = max(last_activity_at, closed_at, created_at) + 7 days`.
- If a conversation is still `open` and has no activity for seven days: sweep auto-closes it and deletes its conversation metadata (and any remaining expired messages) at expiry; audit minimal close/purge event.
- If a conversation remains open with recent activity: it stays open, any message older than seven days is hard-deleted from its own `created_at` + 7 days, and customer/admin APIs show only in-window messages. While active, `last_activity_at` reflects a recent in-window message so at least one message remains; if conversation metadata exists with no in-window messages, the sweep deletes the conversation at its `retention_expires_at`.
- If customer sends a new message after conversation was deleted/expired: create a new conversation; old content cannot be recovered; no linkage to deleted content beyond minimal non-PII audit counts if retained.
- Admin UI/support APIs must not return expired/deleted content; no cache retains it; logs must not retain message content (bot/H2MP logging redaction; journald retention governed by system logs, not H2MP DB; operational log handling should minimize content and follow owner/legal policy).

## 4. Safe deletion of support attachments/temporary references

- H2MP stores only support text/metadata and Telegram File IDs; no binary/file path. Deleting support message rows removes `telegram_file_id`, Telegram message IDs, text and metadata. Telegram-side copy is outside H2MP control; deletion from H2MP does not delete Telegram history/File ID data held by Telegram; never claim deletion from Telegram.
- Never copy support/receipt attachments into H2MP DB/filesystem/backups; backup/restore includes metadata only.
- Temporary references (processed updates, retry/attempt rows, confirmation token hashes after expiry/consumption where nonessential) are deleted/zeroed safely; database vacuum/compaction is not a guarantee of physical erasure on storage media; do not claim secure media erasure unless disk encryption/secure erase implemented (document limitation).
- Expired/consumed sensitive-operation token hashes: delete/zero token hash after operation finalization/expiry plus no later than seven days, while preserving the financial/security operation record and audit metadata (operation records for refunds/withdrawals etc. are financial/security records and retained).
- No orphan support attachments/references; FK `ON DELETE CASCADE` messages with conversation deletion and explicit message purge; indexes updated.

## 5. Backup and restore implications

Existing H2MP backup snapshots the whole DB (`VACUUM INTO`/encrypted archive; PostgreSQL dump/PITR). Without controls, a backup could restore previously deleted support/temporary data. Normative requirements:

1. **Backup scrub:** Before creating a backup archive, create a consistent snapshot copy/transaction and scrub all seven-day-scope temporary/support data from the backup copy (delete support conversations/messages/attachment metadata/temp references/processed updates/resolved transient payloads/expired tokens) while preserving financial/essential records; encrypt/archive the scrubbed snapshot. Live DB is not altered by backup scrub except normal retention purge if due. For SQLite, use snapshot copy then scrub before encryption; for PostgreSQL, dump into staging then scrub/restore-clean before encrypting (or equivalent verified process). If implementation cannot scrub a particular table, document/owner-accept residual backup retention and ensure restore purge; however normative target is no temp/support content in backups.
2. **Mandatory post-restore purge:** After any restore (SQLite offline, PostgreSQL restore/PITR, isolated restore verification), run retention sweep against current UTC **before** exposing panel/support/bot data; all records past `retention_expires_at` are deleted; open conversations past last-activity cutoff auto-closed/deleted. Do not start bot before purge completes; H2MP server should gate support/admin access until purge/reconciliation done.
3. **Restore of in-window data:** Backup may contain support/temp data that was still within its seven-day window at backup time; if restored later, post-restore purge removes records whose original `created_at`/expiry is older than seven days; records still within window may appear until their original expiry, never indefinitely. If a record was manually deleted before expiry after backup, backup scrub avoids preserving it if backup was taken after deletion; an older backup can only be prevented from resurrecting it by backup scrub/restore policy/owner retention; document that restoring an older backup can reintroduce data that existed at backup time until its retention expiry, and no indefinite resurrection is allowed.
4. **Financial/audit records in backup:** Retained per financial/audit retention; restore verifies integrity/schema and no duplicate financial effects (idempotency/ledger constraints). Receipt/support images remain in Telegram; backup restores metadata only; image availability not guaranteed.
5. **PITR:** PostgreSQL WAL/base backups may contain temporary data beyond retention; post-restore purge mandatory; PITR to a time before deletion can restore temp data until original expiry; owner/legal backup retention policy required; no indefinite reappearance.
6. **Restore tests:** verify deleted temp/support rows absent after backup-scrub + restore + purge; financial/ledger/claims/receipt metadata intact; no duplicate financial replay; audit chain verification.

## 6. Retention implementation components (proposed; no code now)

- Retention metadata columns (`retention_expires_at` on support messages/conversations/processed updates; `created_at`/resolution fields on temp records) and indexes (doc 06).
- H2MP retention worker (`retention_sweep` job or server ticker; existing `retention` scheduled job kind exists in migration `0002`/`domain/platform_m9.go:564-569`; implementation must integrate/ensure bounded execution; no new job kind needed if using existing ticker or approved job type).
- Backup scrub hook integrated in backup creation path (`app/backup.go`/installer pre-upgrade backup) and restore post-purge hook in `install/restore.go`/PostgreSQL restore scripts; tests.
- Audit minimal purge records; metrics/doctor for last sweep/backlog/failed deletions; alerts on sweep failure (bounded).
- No legal retention period invented; owner/legal determination needed for financial/audit record retention and closed-account PII erasure.

## 7. Verifiable retention acceptance-test matrix

| Test ID | Preconditions | Operation | Expected | Failure conditions | Evidence |
|---|---|---|---|---|---|
| RET-01 | Support message/conversation/attachment metadata at T0; clock T0+6d23h59m; T0+7d+1h (sweep interval) | Insert message, advance clock, run sweep | At <7d present; at expiry+max interval hard-deleted (text, File ID, message IDs); conversation behavior per §3; no binary storage | Still present after max interval; partial PII remains; wrong clock/UTC | DB/query/audit logs, fake-clock test output |
| RET-02 | Open conversation with messages at T0/T+3d; no activity | Advance to T0+7d+1h, T+3d+7d+1h | Each message deleted 7d after own created_at; open conversation auto-closed/deleted at last_activity+7d; recent messages still present | Old message persists; conversation never closes; new message deleted early | DB rows/queries, API view tests |
| RET-03 | Conversation reopened after expiry/deletion | Send new message after deletion | New conversation created; old content absent; no recovery | Old content reappears; FK/orphan error | API/DB test |
| RET-04 | Processed updates/temp operational rows/resolved effects/notification payloads/tokens | Insert/advance clock/run sweep | Nonessential temp rows/payloads deleted within 7d+interval; unresolved/dead-letter/financial/security records retained | Essential financial/audit deleted; unresolved effect deleted; temp retained | DB/query/audit tests |
| RET-05 | Financial records: users, subscriptions, orders, payments, receipt records, ledger, rewards/commissions/refunds/withdrawals, audit | Advance >7d/run sweep | None deleted by seven-day policy; ledger append-only intact; receipt images never stored | Financial/ledger/claim data deleted; audit chain broken; image stored | DB/ledger/audit tests |
| RET-06 | Backup before deletion (with temp/support data), create backup, delete/expire, restore | Run backup scrub, restore, mandatory purge | Backup contains no/scrubbed temp-support content; restore does not expose expired temp data; in-window data expires normally; no indefinite resurrection; financial data intact | Deleted support/PII restored indefinitely; financial data lost; restore skips purge | Backup inspect/restore drill evidence (SQLite/PostgreSQL) |
| RET-07 | Support attachment metadata/Telegram File ID | Delete/expire/run sweep | Metadata/File ID references deleted; no H2MP file exists; Telegram copy remains outside H2MP (documented) | File copied to H2MP storage; metadata remains; false claim of Telegram deletion | DB/filesystem scan/test |
| RET-08 | Audit separation | Purge support messages with sensitive text | Audit event only counts/categories/timestamps; no text/File IDs/card/token; audit chain verifies | PII/content in audit; chain broken | Audit query/chain verify |
| RET-09 | Concurrent new message/confirmation vs sweep | Race sweep with insert/confirm | No new record deleted before its expiry; no lost update/orphan | New record deleted early; FK error | SQLite/PostgreSQL concurrency tests |
| RET-10 | Restore/PITR with deleted temp data | Restore older backup/PITR | Mandatory purge + scrub behavior documented; expired temp absent; no indefinite resurrection; financial records/claims intact | Expired temp accessible after restore; financial loss | Restore/PITR evidence |

All retention tests are **Specified / Not implemented / Not tested / Not runtime verified** in Phase 0.3.

## 8. Jurisdiction/legal items requiring owner/legal determination

Do not invent legal retention periods. Owner/legal must determine:
- Retention period for financial/order/payment/ledger/audit records required by applicable law/accounting/tax.
- Retention/erasure for customer profile PII and closed accounts.
- Backup/WAL/PITR retention for temporary data and ability to scrub backups vs restore.
- Whether Telegram chat/receipt/support attachment retention/erasure obligations require operational policy or Telegram export/deletion procedures.
- Data-subject deletion requests conflict with financial/audit retention obligations.
