package server

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/pgbackup"
)

func runPGArchive(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: h2mp-server pg-archive encrypt|decrypt|inspect [options]")
		return 2
	}
	action := args[0]
	fs := flag.NewFlagSet("pg-archive "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	inPath := fs.String("in", "", "input dump or archive path")
	outPath := fs.String("out", "", "output archive or decrypted dump path")
	recoveryEnv := fs.String("recovery-key-env", "", "environment variable containing the recovery key (never pass the key in argv)")
	backupID := fs.String("backup-id", "", "non-secret backup identifier")
	pgDumpVersion := fs.String("pg-dump-version", "", "pg_dump --version output")
	pgServerVersion := fs.String("pg-server-version", "", "PostgreSQL server_version value")
	pgServerMajor := fs.Int("pg-server-major", 0, "PostgreSQL server major version")
	schemaVersion := fs.Int("schema-version", 0, "H2MP schema version")
	platformVersion := fs.String("platform-version", "", "H2MP platform version")
	sourceDatabase := fs.String("source-database", "", "source database name (non-secret)")
	recoveryLSN := fs.String("recovery-point-lsn", "", "optional base backup/WAL LSN")
	recoveryTarget := fs.String("recovery-target-time", "", "optional PITR target timestamp")
	jsonOut := fs.Bool("json", false, "emit JSON metadata")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	recoveryKey := ""
	if env := strings.TrimSpace(*recoveryEnv); env != "" {
		recoveryKey = os.Getenv(env)
		if recoveryKey == "" {
			_, _ = fmt.Fprintln(stderr, "error: recovery key environment variable is empty")
			return 2
		}
	}
	switch action {
	case "encrypt":
		if strings.TrimSpace(*inPath) == "" || strings.TrimSpace(*outPath) == "" || recoveryKey == "" || strings.TrimSpace(*backupID) == "" {
			_, _ = fmt.Fprintln(stderr, "error: encrypt requires --in, --out, --backup-id and --recovery-key-env")
			return 2
		}
		meta, err := pgbackup.EncryptDump(*outPath, *inPath, recoveryKey, pgbackup.Metadata{
			BackupID: *backupID, CreatedAt: time.Now().UTC(), ArchiveFormat: "pg_dump_custom",
			PgDumpVersion: *pgDumpVersion, PgServerVersion: *pgServerVersion, PgServerMajor: *pgServerMajor,
			SchemaVersion: *schemaVersion, PlatformVersion: *platformVersion, SourceDatabase: *sourceDatabase,
			RecoveryPointLSN: *recoveryLSN, RecoveryTargetTime: *recoveryTarget,
		})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		return writePGArchiveResult(stdout, *jsonOut, meta)
	case "decrypt":
		if strings.TrimSpace(*inPath) == "" || strings.TrimSpace(*outPath) == "" || recoveryKey == "" {
			_, _ = fmt.Fprintln(stderr, "error: decrypt requires --in, --out and --recovery-key-env")
			return 2
		}
		meta, err := pgbackup.DecryptDump(*inPath, recoveryKey, *outPath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		return writePGArchiveResult(stdout, *jsonOut, meta)
	case "inspect":
		if strings.TrimSpace(*inPath) == "" {
			_, _ = fmt.Fprintln(stderr, "error: inspect requires --in")
			return 2
		}
		meta, err := pgbackup.Inspect(*inPath, recoveryKey)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if *pgServerMajor > 0 || *schemaVersion > 0 {
			targetMajor := *pgServerMajor
			if targetMajor == 0 {
				targetMajor = meta.PgServerMajor
			}
			targetSchema := *schemaVersion
			if targetSchema == 0 {
				targetSchema = meta.SchemaVersion
			}
			if err := pgbackup.CheckCompatibility(meta, targetSchema, targetMajor); err != nil {
				_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
		}
		return writePGArchiveResult(stdout, *jsonOut, meta)
	default:
		_, _ = fmt.Fprintln(stderr, "error: pg-archive action must be encrypt, decrypt or inspect")
		return 2
	}
}

func writePGArchiveResult(stdout io.Writer, jsonOut bool, meta pgbackup.Metadata) int {
	if jsonOut {
		raw, _ := json.Marshal(meta)
		_, _ = fmt.Fprintln(stdout, string(raw))
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "backup_id=%s archive_format=%s pg_major=%d schema=%d sha256=%s size=%s\n",
		meta.BackupID, meta.ArchiveFormat, meta.PgServerMajor, meta.SchemaVersion,
		pgbackup.Fingerprint(meta.ArchiveSHA256), strconv.FormatInt(meta.ArchiveSize, 10))
	return 0
}
