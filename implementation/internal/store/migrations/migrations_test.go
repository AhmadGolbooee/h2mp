package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"h2mp.local/h2mp/internal/store/migrations"
	"h2mp.local/h2mp/internal/testutil"
)

func TestEmbeddedMigrationParityAndChecksums(t *testing.T) {
	testutil.RequireNoError(t, migrations.ValidateParity(), "migration parity")
	sqlite, err := migrations.Load(migrations.DialectSQLite)
	testutil.RequireNoError(t, err, "load sqlite")
	postgres, err := migrations.Load(migrations.DialectPostgres)
	testutil.RequireNoError(t, err, "load postgres")
	testutil.RequireEqual(t, len(sqlite), 11, "sqlite migration count")
	testutil.RequireEqual(t, len(postgres), 11, "postgres migration count")
	expectedNames := []string{"identity_audit", "servers_instances_ops", "users_accounting", "certs_backups_monitoring", "m2_identity_audit", "accounting_quota", "subscription_version", "m9_platform", "m10_network", "m12_remote", "m12_lifecycle"}
	for i := range sqlite {
		testutil.RequireEqual(t, sqlite[i].Version, i+1, "sqlite version sequence")
		testutil.RequireEqual(t, postgres[i].Version, i+1, "postgres version sequence")
		testutil.RequireEqual(t, sqlite[i].Name, expectedNames[i], "sqlite migration name")
		testutil.RequireEqual(t, postgres[i].Name, expectedNames[i], "postgres migration name")
		testutil.RequireEqual(t, len(sqlite[i].Checksum), 64, "sqlite checksum hex length")
		testutil.RequireEqual(t, len(postgres[i].Checksum), 64, "postgres checksum hex length")
		testutil.Require(t, migrations.Checksum([]byte(sqlite[i].SQL)) == sqlite[i].Checksum, "sqlite checksum deterministic")
		testutil.Require(t, len(migrations.Statements(sqlite[i].SQL)) > 0, "sqlite statements non-empty")
		testutil.Require(t, len(migrations.Statements(postgres[i].SQL)) > 0, "postgres statements non-empty")
	}
	// Checksum changes on byte change.
	testutil.Require(t, migrations.Checksum([]byte("a")) != migrations.Checksum([]byte("b")), "checksum distinct")
}

type ledgerDDLGuard struct {
	*sql.DB
	rejectLedgerCreate bool
}

func (g *ledgerDDLGuard) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if g.rejectLedgerCreate && strings.Contains(strings.ToLower(query), "create table if not exists schema_migrations") {
		return nil, errors.New("unexpected schema_migrations DDL on existing ledger")
	}
	return g.DB.ExecContext(ctx, query, args...)
}

func TestRunnerDoesNotIssueLedgerDDLWhenLedgerExists(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "migrations.db"))
	testutil.RequireNoError(t, err, "open sqlite")
	defer db.Close()
	guard := &ledgerDDLGuard{DB: db}
	runner := &migrations.Runner{DB: guard, Dialect: migrations.DialectSQLite}
	version, err := runner.Apply(ctx, 0)
	testutil.RequireNoError(t, err, "initial migrate")
	testutil.RequireEqual(t, version, 11, "initial schema version")
	// A least-privilege runtime role cannot CREATE; a second startup/migrate
	// check against an existing ledger must not issue ledger DDL.
	guard.rejectLedgerCreate = true
	version, err = runner.Apply(ctx, 0)
	testutil.RequireNoError(t, err, "repeat migrate with existing ledger")
	testutil.RequireEqual(t, version, 11, "repeat schema version")
}

func TestStatementSplitterHandlesTriggersAndComments(t *testing.T) {
	sqlText := strings.Join([]string{
		"-- comment only chunk",
		"-- h2mp:statement",
		"CREATE TABLE t (id INTEGER PRIMARY KEY);",
		"-- h2mp:statement",
		"CREATE TRIGGER trg BEFORE UPDATE ON t",
		"BEGIN",
		"    SELECT RAISE(ABORT, 'no');",
		"END;",
		"-- h2mp:statement",
		"",
	}, "\n")
	statements := migrations.Statements(sqlText)
	testutil.RequireEqual(t, len(statements), 2, "statement count")
	testutil.Require(t, strings.Contains(statements[1], "RAISE(ABORT, 'no');"), "trigger body semicolon preserved")
	testutil.Require(t, strings.Contains(statements[1], "END;"), "trigger END preserved")
	// CRLF input normalizes the same way.
	crlf := strings.ReplaceAll(sqlText, "\n", "\r\n")
	testutil.RequireEqual(t, len(migrations.Statements(crlf)), 2, "CRLF statement count")
}
