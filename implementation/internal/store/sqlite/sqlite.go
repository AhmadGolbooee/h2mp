// Package sqlite implements the Mode A persistence adapter over SQLite WAL.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/migrations"
)

const sqliteDriverName = "sqlite"

// Store implements store.Store backed by SQLite.
type Store struct {
	db   *sql.DB
	tx   *sql.Tx
	opts store.Options
}

type queryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) q() queryer {
	if s.tx != nil {
		return s.tx
	}
	return s.db
}

func (s *Store) clock() domain.Clock {
	if s.opts.Clock != nil {
		return s.opts.Clock
	}
	return domain.SystemClock{}
}

func (s *Store) now() time.Time { return s.clock().Now().UTC() }

func (s *Store) nextID() (domain.ID, error) {
	if s.opts.IDs != nil {
		return s.opts.IDs.NewID()
	}
	return domain.NewID()
}

// Open opens a SQLite database file with mandatory private permissions and
// WAL/FULL/foreign_keys/busy_timeout pragmas applied per connection.
func Open(ctx context.Context, path string, opts store.Options) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, domain.ValidationError("db_path", "database path must not be empty")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve sqlite path: %w", err)
	}
	if err := ensurePrivateDatabaseFile(absPath); err != nil {
		return nil, err
	}
	dsn := sqliteDSN(absPath)
	db, err := sql.Open(sqliteDriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	s := &Store{db: db, opts: opts}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite database: %w", err)
	}
	// Tighten permissions again after SQLite may have created WAL/SHM files.
	if runtime.GOOS != "windows" {
		_ = os.Chmod(absPath, 0o600)
	}
	return s, nil
}

func sqliteDSN(absPath string) string {
	slashed := filepath.ToSlash(absPath)
	if runtime.GOOS == "windows" && !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := &url.URL{Scheme: "file", Path: slashed}
	q := u.Query()
	q.Add("_pragma", "busy_timeout(15000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_txlock", "immediate")
	u.RawQuery = q.Encode()
	return u.String()
}

func ensurePrivateDatabaseFile(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create sqlite directory: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("set sqlite directory permissions: %w", err)
		}
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("sqlite database path must be a regular file")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat sqlite database path: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("create sqlite database file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close sqlite database file: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			return fmt.Errorf("set sqlite database permissions: %w", err)
		}
	}
	return nil
}

// Dialect returns the SQLite dialect.
func (s *Store) Dialect() migrations.Dialect { return migrations.DialectSQLite }

// Close closes the underlying database (no-op for a tx-bound store).
func (s *Store) Close() error {
	if s.tx != nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Ping verifies database connectivity.
func (s *Store) Ping(ctx context.Context) error {
	if s.db == nil {
		return errors.New("sqlite store is closed")
	}
	return s.db.PingContext(ctx)
}

// Migrate applies migrations up to target (0 = latest) and returns the version.
func (s *Store) Migrate(ctx context.Context, target int) (int, error) {
	if s.tx != nil {
		return 0, domain.NewError(domain.ProblemMigrationFailed, "cannot migrate inside a transaction")
	}
	runner := &migrations.Runner{DB: s.db, Dialect: migrations.DialectSQLite, Now: s.now}
	return runner.Apply(ctx, target)
}

// SchemaVersion returns the current migration ledger version (0 if absent).
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	if s.db == nil {
		return 0, errors.New("sqlite store is closed")
	}
	return migrations.CurrentVersion(ctx, s.db, migrations.DialectSQLite)
}

// WithTx executes fn in a transaction, reusing an existing transaction if present.
func (s *Store) WithTx(ctx context.Context, fn func(tx store.Store) error) error {
	if s.tx != nil {
		return fn(s)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return store.MapError(err)
	}
	txStore := &Store{db: s.db, tx: tx, opts: s.opts}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := fn(txStore); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return store.MapError(err)
	}
	committed = true
	return nil
}

// BackupTo creates a consistent online backup using VACUUM INTO.
func (s *Store) BackupTo(ctx context.Context, destPath string) error {
	if s.tx != nil {
		return errors.New("cannot back up while a transaction is active")
	}
	if strings.TrimSpace(destPath) == "" || strings.ContainsRune(destPath, '\x00') {
		return domain.ValidationError("dest_path", "backup path is invalid")
	}
	absDest, err := filepath.Abs(destPath)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absDest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	_ = os.Remove(absDest)
	quoted := strings.ReplaceAll(filepath.ToSlash(absDest), "'", "''")
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO '"+quoted+"'"); err != nil {
		return fmt.Errorf("sqlite backup: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(absDest, 0o600); err != nil {
			return fmt.Errorf("set backup permissions: %w", err)
		}
	}
	return nil
}

// VerifyIntegrity runs PRAGMA integrity_check on the current database.
func (s *Store) VerifyIntegrity(ctx context.Context) error {
	var result string
	if err := s.q().QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return store.MapError(err)
	}
	if !strings.EqualFold(result, "ok") {
		return fmt.Errorf("sqlite integrity check failed: %s", result)
	}
	return nil
}

// PRAGMAs returns the effective connection pragmas for verification/tests.
type PRAGMAs struct {
	JournalMode string
	Synchronous int
	ForeignKeys int
	BusyTimeout int
}

// ReadPRAGMAs queries effective pragmas on a single connection.
func (s *Store) ReadPRAGMAs(ctx context.Context) (PRAGMAs, error) {
	var p PRAGMAs
	if err := s.q().QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&p.JournalMode); err != nil {
		return p, err
	}
	if err := s.q().QueryRowContext(ctx, "PRAGMA synchronous").Scan(&p.Synchronous); err != nil {
		return p, err
	}
	if err := s.q().QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&p.ForeignKeys); err != nil {
		return p, err
	}
	if err := s.q().QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&p.BusyTimeout); err != nil {
		return p, err
	}
	return p, nil
}

// DB exposes the underlying database handle for integration tests that need
// raw SQL (e.g., lock/contention tests). It must not be used by application code.
func (s *Store) DB() *sql.DB { return s.db }

// Format helpers.
func formatTS(t time.Time) string { return domain.FormatTimestamp(t) }

func parseTS(value string) (time.Time, error) {
	return domain.ParseTimestamp(value)
}

func formatNullableTS(t *time.Time) any {
	if t == nil {
		return nil
	}
	return domain.FormatTimestamp(*t)
}

func nullStringValue(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullIDValue(id *domain.ID) any {
	if id == nil {
		return nil
	}
	return string(*id)
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func formatTSValue(value string) (time.Time, error) {
	return parseTS(value)
}
