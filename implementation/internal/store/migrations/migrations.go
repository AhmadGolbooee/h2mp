// Package migrations embeds and loads checksummed, dialect-specific SQL
// migrations and provides the transactional migration runner.
package migrations

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Dialect identifies the SQL dialect.
type Dialect string

const (
	DialectSQLite   Dialect = "sqlite"
	DialectPostgres Dialect = "postgres"
)

// StatementDelimiter is the line used to split a migration file into
// individually executed statements (needed for triggers/functions containing semicolons).
const StatementDelimiter = "-- h2mp:statement"

//go:embed sqlite/*.sql postgres/*.sql
var embeddedFS embed.FS

// Migration is one versioned migration file.
type Migration struct {
	Version  int
	Name     string
	Filename string
	SQL      string
	Checksum string
}

var filenameRegexp = regexp.MustCompile(`^([0-9]{4})_([a-z0-9_]+)\.sql$`)

// Load returns the embedded migrations for dialect sorted by version.
func Load(dialect Dialect) ([]Migration, error) {
	dir := string(dialect) + "/*.sql"
	entries, err := fs.Glob(embeddedFS, dir)
	if err != nil {
		return nil, fmt.Errorf("glob migrations for %s: %w", dialect, err)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no embedded migrations for dialect %s", dialect)
	}
	migrations := make([]Migration, 0, len(entries))
	for _, path := range entries {
		base := path[strings.LastIndex(path, "/")+1:]
		matches := filenameRegexp.FindStringSubmatch(base)
		if matches == nil {
			return nil, fmt.Errorf("invalid migration filename %q", base)
		}
		version, err := strconv.Atoi(matches[1])
		if err != nil || version < 1 {
			return nil, fmt.Errorf("invalid migration version in %q", base)
		}
		data, err := embeddedFS.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read embedded migration %s: %w", path, err)
		}
		migrations = append(migrations, Migration{
			Version:  version,
			Name:     matches[2],
			Filename: base,
			SQL:      string(data),
			Checksum: Checksum(data),
		})
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].Version < migrations[j].Version })
	for i, migration := range migrations {
		if migration.Version != i+1 {
			return nil, fmt.Errorf("migration versions for %s must be contiguous from 1; got %d at index %d", dialect, migration.Version, i)
		}
		if len(Statements(migration.SQL)) == 0 {
			return nil, fmt.Errorf("migration %s contains no statements", migration.Filename)
		}
	}
	return migrations, nil
}

// ValidateParity verifies both dialects have the same version/name sequence.
func ValidateParity() error {
	sqliteMigrations, err := Load(DialectSQLite)
	if err != nil {
		return err
	}
	postgresMigrations, err := Load(DialectPostgres)
	if err != nil {
		return err
	}
	if len(sqliteMigrations) != len(postgresMigrations) {
		return fmt.Errorf("migration count mismatch: sqlite=%d postgres=%d", len(sqliteMigrations), len(postgresMigrations))
	}
	for i := range sqliteMigrations {
		if sqliteMigrations[i].Version != postgresMigrations[i].Version || sqliteMigrations[i].Name != postgresMigrations[i].Name {
			return fmt.Errorf("migration parity mismatch at index %d: sqlite=%04d_%s postgres=%04d_%s",
				i, sqliteMigrations[i].Version, sqliteMigrations[i].Name,
				postgresMigrations[i].Version, postgresMigrations[i].Name)
		}
	}
	return nil
}

// Checksum returns the lowercase hex SHA-256 of raw migration bytes.
func Checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Statements splits a migration SQL string on StatementDelimiter lines.
func Statements(sqlText string) []string {
	var statements []string
	var current []string
	flush := func() {
		stmt := strings.TrimSpace(strings.Join(current, "\n"))
		current = current[:0]
		if stmt == "" {
			return
		}
		// Skip chunks that contain only SQL comments.
		hasCode := false
		for _, line := range strings.Split(stmt, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasPrefix(trimmed, "--") {
				hasCode = true
				break
			}
		}
		if hasCode {
			statements = append(statements, stmt)
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(sqlText, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == StatementDelimiter {
			flush()
			continue
		}
		current = append(current, line)
	}
	flush()
	return statements
}
