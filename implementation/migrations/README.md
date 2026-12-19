# Migrations

- M0 contained no SQL; M1 implemented the embedded migration runner and migrations.
- Actual embedded SQL lives in `internal/store/migrations/sqlite/` and `internal/store/migrations/postgres/` (same version/name sequence, dialect-specific SQL and checksums). See `docs/persistence.md`.
- Migration rules (implemented in M1):
  - forward-only, versioned, deterministic, embedded migration files (`NNNN_name.sql`);
  - statements split by a `-- h2mp:statement` line so triggers/functions can contain semicolons;
  - SHA-256 checksum recorded in `schema_migrations`; checksum tamper rejected;
  - refuse a database schema newer than the binary supports;
  - each migration applied in a transaction with its ledger row; failed migration rolls back DDL and ledger;
  - PostgreSQL runner takes a session advisory lock; SQLite uses `BEGIN IMMEDIATE`/WAL serialization;
  - tested fresh, upgrade, failed migration, checksum tamper, newer-schema, and dual-dialect contract paths on SQLite and PostgreSQL.
- Root `migrations/` remains a documented placeholder/policy location; SQL is embedded from the store package so binaries are self-contained.
