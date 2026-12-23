package sqlite_test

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
	testutil.RequireEqual(t, version, 12, "initial schema version")
	// A least-privilege runtime role cannot CREATE; a second startup/migrate
	// check against an existing ledger must not issue ledger DDL.
	guard.rejectLedgerCreate = true
	version, err = runner.Apply(ctx, 0)
	testutil.RequireNoError(t, err, "repeat migrate with existing ledger")
	testutil.RequireEqual(t, version, 12, "repeat schema version")
}
