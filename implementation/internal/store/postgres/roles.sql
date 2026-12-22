-- PostgreSQL least-privilege roles for H2MP Centralized Mode (M12).
-- Operator supplies real credentials via psql variables / secret manager; no
-- default password is stored in this repository.
--
-- This file is idempotent and intentionally supports the documented two-phase
-- setup:
--   1. Run it BEFORE migrations to create the migration and runtime roles.
--   2. Run migrations/bootstrap with the migration role.
--   3. Run this file AGAIN after migrations to apply runtime grants and the
--      audit_events append-only revoke to the now-existing tables.
--
-- Example (run as a database administrator after selecting the database):
--   \set migration_role h2mp_migrator
--   \set app_role h2mp_app
--   \set app_password 'REPLACE_WITH_SECRET_FROM_SECRET_MANAGER'
--   \i internal/store/postgres/roles.sql
--
-- The migration role owns schema DDL; the application role runs DML only and
-- cannot UPDATE/DELETE/TRUNCATE audit_events. Triggers additionally enforce
-- append-only. Use PostgreSQL TLS (`sslmode=verify-full` with a trusted CA)
-- when the database is not on a private loopback socket.

SELECT format('CREATE ROLE %I LOGIN', :'migration_role')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'migration_role') \gexec
SELECT format('CREATE ROLE %I LOGIN PASSWORD %L', :'app_role', :'app_password')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'app_role') \gexec

GRANT CONNECT ON DATABASE :"DBNAME" TO :"migration_role", :"app_role";
GRANT USAGE, CREATE ON SCHEMA public TO :"migration_role";
GRANT USAGE ON SCHEMA public TO :"app_role";

-- Run migrations as migration_role, then apply the runtime grants below.
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO :"app_role";
SELECT format('REVOKE UPDATE, DELETE, TRUNCATE ON TABLE audit_events FROM %I', :'app_role')
WHERE to_regclass('public.audit_events') IS NOT NULL \gexec
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO :"app_role";

-- Future tables created by migration_role automatically grant DML to the app
-- role; audit_events remains append-only through triggers and the explicit
-- revoke above. Re-run this file after migrations/adding an audit table to
-- apply the audit_events revoke to the real table.
ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role" IN SCHEMA public
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO :"app_role";
ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role" IN SCHEMA public
  GRANT USAGE, SELECT ON SEQUENCES TO :"app_role";

-- Optional hardening for a dedicated database:
-- ALTER ROLE :"app_role" SET statement_timeout = '30s';
-- ALTER ROLE :"app_role" SET idle_in_transaction_session_timeout = '60s';
