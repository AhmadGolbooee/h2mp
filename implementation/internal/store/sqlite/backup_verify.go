package sqlite

import (
	"context"
	"errors"
	"os"
	"strings"

	"h2mp.local/h2mp/internal/store"
)

// VerifyDatabaseFile opens an isolated SQLite database file, runs integrity
// checks and returns its schema version. It is used by the M9 backup restore
// verification path and never touches the live store.
func (s *Store) VerifyDatabaseFile(ctx context.Context, path string) (int, error) {
	if strings.TrimSpace(path) == "" {
		return 0, errors.New("database file path is required")
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return 0, errors.New("database file not found")
	}
	isolated, err := Open(ctx, path, store.Options{})
	if err != nil {
		return 0, err
	}
	defer isolated.Close()
	if err := isolated.VerifyIntegrity(ctx); err != nil {
		return 0, err
	}
	return isolated.SchemaVersion(ctx)
}
