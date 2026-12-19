# Migrations (M0 placeholder)

- M0 has **no database schema and no migrations**. No database driver is included in M0.
- The first real migration (`0001_...`) begins in M1 after the persistence design gate **G-B13** is frozen.
- Planned migration rules (to be implemented in M1):
  - forward-only, versioned, deterministic, embedded migration files;
  - SHA-256 checksum recorded in `schema_migrations`; checksum tamper rejected;
  - refuse a database schema newer than the binary supports;
  - tested fresh, upgrade, failed migration, and backup/restore paths on both SQLite and PostgreSQL;
  - pre-migration backup and recoverable failure state;
  - migration runner serialized by a single lease in centralized mode;
  - no destructive schema change without explicit backup/rollback procedure.
- No SQL files exist in M0.
