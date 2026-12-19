-- PostgreSQL least-privilege role template (M1 preparation; not executed by tests).
-- Operator supplies real credentials via psql variables / secret manager; no default password is stored here.
-- Usage example (run as a database admin, after selecting the target database):
--   \set migration_role h2mp_migrator
--   \set app_role h2mp_app
--   \set app_password 'REPLACE_WITH_SECRET_FROM_SECRET_MANAGER'
--   \i internal/store/postgres/roles.sql
--
-- The migration role owns schema DDL; the application role runs DML only and
-- cannot UPDATE/DELETE audit_events. Triggers additionally enforce append-only.

CREATE ROLE :"migration_role" LOGIN;
CREATE ROLE :"app_role" LOGIN PASSWORD :'app_password';

GRANT CONNECT ON DATABASE :"DBNAME" TO :"migration_role", :"app_role";
GRANT USAGE, CREATE ON SCHEMA public TO :"migration_role";
GRANT USAGE ON SCHEMA public TO :"app_role";

-- Migrations run as migration_role; application role gets DML after schema exists.
-- Apply the following grants after running migrations (or via default privileges):
-- GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO :"app_role";
-- REVOKE UPDATE, DELETE ON TABLE audit_events FROM :"app_role";
-- GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO :"app_role";
--
-- Example default privileges for future tables created by migration_role:
-- ALTER DEFAULT PRIVILEGES FOR ROLE :"migration_role" IN SCHEMA public
--   GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO :"app_role";
