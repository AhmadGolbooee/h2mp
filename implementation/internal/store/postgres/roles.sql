-- PostgreSQL least-privilege roles for H2MP Centralized Mode (M12).
-- Operator supplies real credentials via psql variables / secret manager; no
-- default password is stored in this repository.
--
-- Example (run as a database administrator after selecting the database):
--   \set migration_role h2mp_migrator
--   \set app_role h2mp_app
--   \set app_password 'REPLACE_WITH_SECRET_FROM_SECRET_MANAGER'
--   \i internal/store/postgres/roles.sql
--
-- The migration role owns schema DDL; the application role runs DML only and
-- cannot UPDATE/DELETE audit_events. Triggers additionally enforce append-only.
-- Use PostgreSQL TLS (`sslmode=verify-full` with a trusted CA) when the
-- database is not on a private loopback socket.

CREATE ROLE :"migration_role" LOGIN;
CREATE ROLE :"app_role" LOGIN PASSWORD :'app_password';

GRANT CONNECT ON DATABASE :"DBNAME" TO :"migration_role", :"app_role";
GRANT USAGE, CREATE ON SCHEMA public TO :"migration_role";
GRANT USAGE ON SCHEMA public TO :"app_role";

-- Run migrations as migration_role, then apply the runtime grants below.
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO :"app_role";
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE audit_events FROM :"app_role";
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO :"app_role";

-- Future tables created by migration_role automatically grant DML to the app
-- role; audit_events remains append-only through triggers and the explicit
-- revoke above. Re-run the revoke after adding any new audit table.
ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role" IN SCHEMA public
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO :"app_role";
ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role" IN SCHEMA public
  GRANT USAGE, SELECT ON SEQUENCES TO :"app_role";

-- Optional hardening for a dedicated database:
-- ALTER ROLE :"app_role" SET statement_timeout = '30s';
-- ALTER ROLE :"app_role" SET idle_in_transaction_session_timeout = '60s';