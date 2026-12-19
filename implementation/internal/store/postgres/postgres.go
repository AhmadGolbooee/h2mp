// Package postgres implements the Mode B persistence adapter over PostgreSQL.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/migrations"
)

// Store implements store.Store backed by PostgreSQL.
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

// Open connects to PostgreSQL using a caller-supplied DSN. No default password
// or connection settings are embedded.
func Open(ctx context.Context, dsn string, opts store.Options) (*Store, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, domain.ValidationError("dsn", "postgres dsn must not be empty")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres database: %w", err)
	}
	db.SetMaxOpenConns(16)
	db.SetMaxIdleConns(4)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping postgres database: %w", err)
	}
	return &Store{db: db, opts: opts}, nil
}

// Dialect returns the PostgreSQL dialect.
func (s *Store) Dialect() migrations.Dialect { return migrations.DialectPostgres }

// Close closes the underlying database (no-op for tx-bound stores).
func (s *Store) Close() error {
	if s.tx != nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Ping verifies connectivity.
func (s *Store) Ping(ctx context.Context) error {
	if s.db == nil {
		return errors.New("postgres store is closed")
	}
	return s.db.PingContext(ctx)
}

// Migrate applies migrations up to target (0 = latest) and returns the version.
func (s *Store) Migrate(ctx context.Context, target int) (int, error) {
	if s.tx != nil {
		return 0, domain.NewError(domain.ProblemMigrationFailed, "cannot migrate inside a transaction")
	}
	runner := &migrations.Runner{DB: s.db, Dialect: migrations.DialectPostgres, Now: s.now}
	return runner.Apply(ctx, target)
}

// SchemaVersion returns the current migration ledger version (0 if absent).
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	if s.db == nil {
		return 0, errors.New("postgres store is closed")
	}
	return migrations.CurrentVersion(ctx, s.db, migrations.DialectPostgres)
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

// DB exposes the raw handle for integration tests; application code must not use it.
func (s *Store) DB() *sql.DB { return s.db }
