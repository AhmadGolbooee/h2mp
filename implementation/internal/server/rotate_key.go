package server

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/store/sqlite"
)

func runRotateKey(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rotate-key", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbDriver := fs.String("db-driver", "sqlite", "database driver: sqlite or postgres")
	dbPath := fs.String("db", "h2mp.db", "SQLite database path")
	postgresDSNFile := fs.String("postgres-dsn-file", "", "0600 file containing the PostgreSQL DSN")
	masterKey := fs.String("master-key", crypto.DefaultMasterKeyPath, "current master key file path")
	newMasterKey := fs.String("new-master-key", "", "new master key file path generated offline via keygen")
	dryRun := fs.Bool("dry-run", false, "validate and rewrap in memory without changing data or key files")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: rotate-key accepts no positional arguments")
		return 2
	}
	if strings.TrimSpace(*newMasterKey) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --new-master-key is required")
		return 2
	}
	oldPath, _ := filepath.Abs(*masterKey)
	newPath, _ := filepath.Abs(*newMasterKey)
	if oldPath == newPath {
		_, _ = fmt.Fprintln(stderr, "error: old and new master key paths must differ")
		return 2
	}
	oldMaster, err := crypto.LoadMasterKeyFile(oldPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: load current master key: %v\n", err)
		return 1
	}
	newMaster, err := crypto.LoadMasterKeyFile(newPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: load new master key: %v\n", err)
		return 1
	}
	ctx := context.Background()
	driver := strings.ToLower(strings.TrimSpace(*dbDriver))
	if driver != "sqlite" && driver != "postgres" {
		_, _ = fmt.Fprintln(stderr, "error: db driver must be sqlite or postgres")
		return 2
	}
	var data store.Store
	if driver == "postgres" {
		if strings.TrimSpace(*postgresDSNFile) == "" {
			_, _ = fmt.Fprintln(stderr, "error: PostgreSQL DSN file is required")
			return 2
		}
		dsn, readErr := readSecretFile(*postgresDSNFile, 8*1024)
		if readErr != nil {
			_, _ = fmt.Fprintf(stderr, "error: read postgres dsn file: %v\n", readErr)
			return 2
		}
		pg, openErr := postgres.Open(ctx, dsn, store.Options{})
		if openErr != nil {
			_, _ = fmt.Fprintf(stderr, "error: open postgres database: %v\n", openErr)
			return 1
		}
		data = pg
	} else {
		st, openErr := sqlite.Open(ctx, *dbPath, store.Options{})
		if openErr != nil {
			_, _ = fmt.Fprintf(stderr, "error: open sqlite database: %v\n", openErr)
			return 1
		}
		data = st
	}
	defer data.Close()
	cfg := app.DefaultConfig()
	svc, err := app.New(app.Options{Store: data, MasterKey: oldMaster, Config: cfg, Version: Version})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: initialize service: %v\n", err)
		return 1
	}
	report, err := svc.RotateMasterKeyData(ctx, newMaster, *dryRun)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: rotate master key data: %v\n", err)
		return 1
	}
	if !*dryRun {
		if err := swapMasterKeyFile(oldPath, newPath); err != nil {
			// Best-effort rollback of database data to the old master key.
			rollbackSvc, rollbackErr := app.New(app.Options{Store: data, MasterKey: newMaster, Config: cfg, Version: Version})
			if rollbackErr == nil {
				_, _ = rollbackSvc.RotateMasterKeyData(ctx, oldMaster, false)
			}
			_, _ = fmt.Fprintf(stderr, "error: swap master key file: %v\n", err)
			return 1
		}
	}
	raw, _ := json.MarshalIndent(report, "", "  ")
	_, _ = fmt.Fprintln(stdout, string(raw))
	return 0
}

func swapMasterKeyFile(oldPath, newPath string) error {
	oldBytes, err := os.ReadFile(oldPath)
	if err != nil {
		return err
	}
	newBytes, err := os.ReadFile(newPath)
	if err != nil {
		return err
	}
	dir := filepath.Dir(oldPath)
	backupPath := oldPath + ".previous"
	if _, statErr := os.Stat(backupPath); statErr == nil {
		backupPath = fmt.Sprintf("%s.previous.%d", oldPath, time.Now().UnixNano())
	}
	if err := os.WriteFile(backupPath, oldBytes, 0o600); err != nil {
		return fmt.Errorf("write previous key backup: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".master-key-rotate-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(newBytes); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil && os.PathSeparator != '\\' {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, oldPath); err != nil {
		if removeErr := os.Remove(oldPath); removeErr != nil {
			_ = os.Remove(tmpPath)
			return errors.Join(err, removeErr)
		}
		if renameErr := os.Rename(tmpPath, oldPath); renameErr != nil {
			_ = os.Remove(tmpPath)
			return renameErr
		}
	}
	return nil
}
