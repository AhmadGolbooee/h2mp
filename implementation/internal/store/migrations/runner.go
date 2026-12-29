package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// Queryer is implemented by both *sql.DB and *sql.Conn.
type Queryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// Runner applies embedded migrations transactionally.
type Runner struct {
	DB      Queryer
	Dialect Dialect
	Now     func() time.Time
}

const postgresMigrationLockKey int64 = 727274001

// Apply applies pending migrations up to target (0 = latest) and returns the
// resulting schema version. Checksum tampering and newer schemas fail closed.
func (r *Runner) Apply(ctx context.Context, target int) (int, error) {
	if r.DB == nil {
		return 0, domain.NewError(domain.ProblemMigrationFailed, "migration database is nil")
	}
	loaded, err := Load(r.Dialect)
	if err != nil {
		return 0, domain.WrapError(domain.ProblemMigrationFailed, "load migrations", err)
	}
	return r.applyLoaded(ctx, loaded, target)
}

// ApplyMigrations applies a supplied migration list; intended for migration tests
// and controlled tooling. target 0 means latest.
func ApplyMigrations(ctx context.Context, db Queryer, dialect Dialect, list []Migration, target int, now func() time.Time) (int, error) {
	runner := &Runner{DB: db, Dialect: dialect, Now: now}
	return runner.applyLoaded(ctx, list, target)
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

func (r *Runner) applyLoaded(ctx context.Context, list []Migration, target int) (int, error) {
	if len(list) == 0 {
		return 0, domain.NewError(domain.ProblemMigrationFailed, "migration list is empty")
	}
	maxVersion := list[len(list)-1].Version
	if target < 0 || target > maxVersion {
		return 0, domain.ValidationError("target", "migration target %d is outside supported range 0..%d", target, maxVersion)
	}
	if target == 0 {
		target = maxVersion
	}

	queryer := r.DB
	var conn *sql.Conn
	if r.Dialect == DialectPostgres {
		if db, ok := r.DB.(*sql.DB); ok {
			var err error
			conn, err = db.Conn(ctx)
			if err != nil {
				return 0, domain.WrapError(domain.ProblemMigrationFailed, "acquire migration connection", err)
			}
			defer conn.Close()
			queryer = conn
			if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", postgresMigrationLockKey); err != nil {
				return 0, domain.WrapError(domain.ProblemMigrationFailed, "acquire migration advisory lock", err)
			}
			defer func() {
				_, _ = conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", postgresMigrationLockKey)
			}()
		}
	}

	if err := r.ensureLedger(ctx, queryer); err != nil {
		return 0, domain.WrapError(domain.ProblemMigrationFailed, "ensure migration ledger", err)
	}

	appliedRows, err := queryer.QueryContext(ctx, "SELECT version, name, checksum FROM schema_migrations ORDER BY version")
	if err != nil {
		return 0, domain.WrapError(domain.ProblemMigrationFailed, "read migration ledger", err)
	}
	type appliedRow struct {
		version  int
		name     string
		checksum string
	}
	var applied []appliedRow
	for appliedRows.Next() {
		var row appliedRow
		if err := appliedRows.Scan(&row.version, &row.name, &row.checksum); err != nil {
			appliedRows.Close()
			return 0, domain.WrapError(domain.ProblemMigrationFailed, "scan migration ledger", err)
		}
		applied = append(applied, row)
	}
	if err := appliedRows.Err(); err != nil {
		appliedRows.Close()
		return 0, domain.WrapError(domain.ProblemMigrationFailed, "iterate migration ledger", err)
	}
	appliedRows.Close()

	byVersion := make(map[int]Migration, len(list))
	for _, migration := range list {
		byVersion[migration.Version] = migration
	}
	current := 0
	for _, row := range applied {
		migration, ok := byVersion[row.version]
		if !ok {
			if row.version > maxVersion {
				return 0, domain.NewErrorf(domain.ProblemSchemaNewer, "database schema version %d is newer than binary supports (%d)", row.version, maxVersion)
			}
			return 0, domain.NewErrorf(domain.ProblemChecksumMismatch, "database schema version %d is not in this binary's migrations", row.version)
		}
		if row.checksum != migration.Checksum {
			return 0, domain.NewErrorf(domain.ProblemChecksumMismatch, "migration checksum mismatch for version %d", row.version)
		}
		if row.name != migration.Name {
			return 0, domain.NewErrorf(domain.ProblemChecksumMismatch, "migration name mismatch for version %d", row.version)
		}
		if row.version > current {
			current = row.version
		}
	}
	if current > maxVersion {
		return 0, domain.NewErrorf(domain.ProblemSchemaNewer, "database schema version %d is newer than binary supports (%d)", current, maxVersion)
	}

	for _, migration := range list {
		if migration.Version <= current || migration.Version > target {
			continue
		}
		if err := r.applyOne(ctx, queryer, migration); err != nil {
			return current, err
		}
		current = migration.Version
	}
	if current >= 18 {
		if err := r.backfillMultisub(ctx, queryer); err != nil {
			return current, err
		}
	}
	return current, nil
}

func migrationDisablesForeignKeys(sqlText string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(sqlText, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "-- h2mp:foreign_keys=off" {
			return true
		}
	}
	return false
}

func (r *Runner) applyOne(ctx context.Context, q Queryer, migration Migration) error {
	statements := Statements(migration.SQL)
	if len(statements) == 0 {
		return domain.NewErrorf(domain.ProblemMigrationFailed, "migration %04d_%s has no statements", migration.Version, migration.Name)
	}
	// SQLite migrations that rebuild parent tables must run on a dedicated
	// connection with foreign_keys=OFF outside the transaction, then validate
	// with PRAGMA foreign_key_check before committing.
	if r.Dialect == DialectSQLite && migrationDisablesForeignKeys(migration.SQL) {
		var conn *sql.Conn
		var err error
		type connProvider interface {
			Conn(context.Context) (*sql.Conn, error)
		}
		if provider, ok := q.(connProvider); ok {
			conn, err = provider.Conn(ctx)
			if err != nil {
				return domain.WrapError(domain.ProblemMigrationFailed, "acquire migration connection", err)
			}
			defer conn.Close()
		} else if c, ok := q.(*sql.Conn); ok {
			conn = c
		} else {
			return domain.NewErrorf(domain.ProblemMigrationFailed, "migration %04d_%s requires a dedicated sqlite connection", migration.Version, migration.Name)
		}
		if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, "disable sqlite foreign keys for migration", err)
		}
		defer func() { _, _ = conn.ExecContext(context.Background(), "PRAGMA foreign_keys=ON") }()
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, fmt.Sprintf("begin migration %04d_%s", migration.Version, migration.Name), err)
		}
		committed := false
		defer func() {
			if !committed {
				_ = tx.Rollback()
			}
		}()
		for i, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return domain.WrapError(domain.ProblemMigrationFailed,
					fmt.Sprintf("migration %04d_%s statement %d failed", migration.Version, migration.Name, i+1), err)
			}
		}
		rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
		if err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, "foreign_key_check failed", err)
		}
		violation := rows.Next()
		rowsErr := rows.Err()
		rows.Close()
		if rowsErr != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, "foreign_key_check failed", rowsErr)
		}
		if violation {
			return domain.NewErrorf(domain.ProblemMigrationFailed, "migration %04d_%s foreign_key_check found violations", migration.Version, migration.Name)
		}
		now := r.now()
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, checksum, applied_at) VALUES (?, ?, ?, ?)",
			migration.Version, migration.Name, migration.Checksum, domain.FormatTimestamp(now)); err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed,
				fmt.Sprintf("record migration %04d_%s", migration.Version, migration.Name), err)
		}
		if err := tx.Commit(); err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed,
				fmt.Sprintf("commit migration %04d_%s", migration.Version, migration.Name), err)
		}
		committed = true
		return nil
	}
	tx, err := q.BeginTx(ctx, nil)
	if err != nil {
		return domain.WrapError(domain.ProblemMigrationFailed, fmt.Sprintf("begin migration %04d_%s", migration.Version, migration.Name), err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	for i, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed,
				fmt.Sprintf("migration %04d_%s statement %d failed", migration.Version, migration.Name, i+1), err)
		}
	}
	now := r.now()
	var insertSQL string
	var args []any
	if r.Dialect == DialectPostgres {
		insertSQL = "INSERT INTO schema_migrations(version, name, checksum, applied_at) VALUES ($1, $2, $3, $4)"
		args = []any{migration.Version, migration.Name, migration.Checksum, now}
	} else {
		insertSQL = "INSERT INTO schema_migrations(version, name, checksum, applied_at) VALUES (?, ?, ?, ?)"
		args = []any{migration.Version, migration.Name, migration.Checksum, domain.FormatTimestamp(now)}
	}
	if _, err := tx.ExecContext(ctx, insertSQL, args...); err != nil {
		return domain.WrapError(domain.ProblemMigrationFailed,
			fmt.Sprintf("record migration %04d_%s", migration.Version, migration.Name), err)
	}
	if err := tx.Commit(); err != nil {
		return domain.WrapError(domain.ProblemMigrationFailed,
			fmt.Sprintf("commit migration %04d_%s", migration.Version, migration.Name), err)
	}
	committed = true
	return nil
}

func (r *Runner) ensureLedger(ctx context.Context, db Queryer) error {
	// A least-privilege runtime role has DML but no CREATE privilege. It must be
	// able to start against an already-migrated database, so check for the
	// ledger before issuing DDL; fresh databases still create it here.
	var exists int
	var check string
	if r.Dialect == DialectPostgres {
		check = `SELECT CASE WHEN to_regclass('schema_migrations') IS NULL THEN 0 ELSE 1 END`
	} else {
		check = `SELECT CASE WHEN EXISTS (SELECT 1 FROM sqlite_master WHERE type='table' AND name='schema_migrations') THEN 1 ELSE 0 END`
	}
	if err := db.QueryRowContext(ctx, check).Scan(&exists); err != nil {
		return err
	}
	if exists != 0 {
		return nil
	}
	var statement string
	if r.Dialect == DialectPostgres {
		statement = `CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			checksum TEXT NOT NULL,
			applied_at TIMESTAMPTZ NOT NULL
		)`
	} else {
		statement = `CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			checksum TEXT NOT NULL,
			applied_at TEXT NOT NULL
		)`
	}
	_, err := db.ExecContext(ctx, statement)
	return err
}

// CurrentVersion returns the highest applied schema version, or 0 if the ledger
// does not exist yet.
func CurrentVersion(ctx context.Context, db *sql.DB, dialect Dialect) (int, error) {
	var version int
	var err error
	if dialect == DialectPostgres {
		err = db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version)
	} else {
		err = db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version)
	}
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "no such table") || strings.Contains(msg, "does not exist") || strings.Contains(msg, "42p01") {
			return 0, nil
		}
		return 0, err
	}
	return version, nil
}

// IsMigrationError reports whether err is a migration/domain error with the given code.
func IsMigrationError(err error, code domain.ProblemCode) bool {
	return domain.IsCode(err, code)
}
