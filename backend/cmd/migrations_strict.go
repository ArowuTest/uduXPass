package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const baselineThroughVersion = "039"
const migrationAdvisoryLockKey int64 = 774615123400

var versionedMigrationPattern = regexp.MustCompile(`^([0-9]{3}[a-z]?)_.+\.sql$`)

// The original migration runner recorded add_categories.sql as version "add"
// before numeric/checksum enforcement existed. That compatibility file was later
// removed from the executable chain, but the historical ledger row remains on
// long-lived databases. It is known, non-executable history and must not block all
// newer security migrations. Unknown orphaned versions remain fatal.
var knownLegacyLedgerVersions = map[string]struct{}{
	"add": {},
}

type strictMigration struct {
	Version  string
	Filename string
	Path     string
	SQL      []byte
	Checksum string
}

type appliedMigration struct {
	Filename string
	Checksum string
}

func migrationChecksum(contents []byte) string {
	digest := sha256.Sum256(contents)
	return hex.EncodeToString(digest[:])
}

func migrationVersion(filename string) (string, bool) {
	match := versionedMigrationPattern.FindStringSubmatch(filename)
	if len(match) != 2 {
		return "", false
	}
	return match[1], true
}

func baselineIncludes(version string) bool {
	return version != "000" && version <= baselineThroughVersion
}

func isKnownLegacyLedgerVersion(version string) bool {
	_, ok := knownLegacyLedgerVersions[strings.ToLower(strings.TrimSpace(version))]
	return ok
}

// stripOuterTransaction removes an optional top-level BEGIN/COMMIT wrapper from
// a legacy SQL file. The migration runner itself owns the transaction; retaining
// the wrapper would allow a file to commit independently of its migration record.
func stripOuterTransaction(contents []byte) string {
	lines := strings.Split(string(contents), "\n")
	first := -1
	last := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}
		if first == -1 {
			first = i
		}
		last = i
	}
	if first >= 0 && strings.EqualFold(strings.TrimSpace(lines[first]), "BEGIN;") {
		lines[first] = ""
	}
	if last >= 0 && strings.EqualFold(strings.TrimSpace(lines[last]), "COMMIT;") {
		lines[last] = ""
	}
	return strings.Join(lines, "\n")
}

func loadStrictMigrations(dir string) ([]strictMigration, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations directory %s: %w", dir, err)
	}
	seen := map[string]string{}
	migrations := make([]strictMigration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, ok := migrationVersion(entry.Name())
		if !ok {
			// This repository contains one pre-versioning compatibility file. It is
			// intentionally ignored; all executable migrations must be versioned.
			log.Printf("[migrate] ignoring unversioned SQL file %s", entry.Name())
			continue
		}
		if previous, exists := seen[version]; exists {
			return nil, fmt.Errorf("duplicate migration version %s: %s and %s", version, previous, entry.Name())
		}
		seen[version] = entry.Name()
		path := filepath.Join(dir, entry.Name())
		contents, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", entry.Name(), err)
		}
		migrations = append(migrations, strictMigration{
			Version: version, Filename: entry.Name(), Path: path,
			SQL: contents, Checksum: migrationChecksum(contents),
		})
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].Version < migrations[j].Version })
	return migrations, nil
}

func ensureMigrationLedger(ctx context.Context, conn *sql.Conn) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS schema_migrations (
			version VARCHAR(32) PRIMARY KEY,
			filename TEXT,
			checksum CHAR(64),
			applied_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
		)`,
		`ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS filename TEXT`,
		`ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS checksum CHAR(64)`,
	}
	for _, statement := range statements {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("prepare migration ledger: %w", err)
		}
	}
	return nil
}

func readAppliedMigrations(ctx context.Context, conn *sql.Conn) (map[string]appliedMigration, error) {
	rows, err := conn.QueryContext(ctx, `SELECT version, COALESCE(filename, ''), COALESCE(checksum, '') FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("read migration ledger: %w", err)
	}
	defer rows.Close()
	result := map[string]appliedMigration{}
	for rows.Next() {
		var version, filename, checksum string
		if err := rows.Scan(&version, &filename, &checksum); err != nil {
			return nil, fmt.Errorf("scan migration ledger: %w", err)
		}
		result[version] = appliedMigration{Filename: filename, Checksum: checksum}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate migration ledger: %w", err)
	}
	return result, nil
}

func recordMigration(ctx context.Context, tx *sql.Tx, migration strictMigration) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO schema_migrations (version, filename, checksum, applied_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (version) DO UPDATE SET
			filename = EXCLUDED.filename,
			checksum = EXCLUDED.checksum`,
		migration.Version, migration.Filename, migration.Checksum,
	)
	return err
}

func verifyOrBackfillApplied(ctx context.Context, conn *sql.Conn, migrations []strictMigration, applied map[string]appliedMigration) error {
	byVersion := map[string]strictMigration{}
	for _, migration := range migrations {
		byVersion[migration.Version] = migration
	}
	allowBackfill := !isProductionLike() || isTrue(os.Getenv("MIGRATION_BACKFILL_CHECKSUMS"))
	for version, ledger := range applied {
		migration, exists := byVersion[version]
		if !exists {
			if isKnownLegacyLedgerVersion(version) {
				log.Printf("[migrate] retaining known pre-versioning ledger row %s", version)
				continue
			}
			return fmt.Errorf("applied migration %s has no corresponding SQL file", version)
		}
		if ledger.Checksum == "" {
			if !allowBackfill {
				return fmt.Errorf("migration %s predates checksum enforcement; run one controlled deployment with MIGRATION_BACKFILL_CHECKSUMS=true", version)
			}
			if _, err := conn.ExecContext(ctx, `UPDATE schema_migrations SET filename=$1, checksum=$2 WHERE version=$3`, migration.Filename, migration.Checksum, version); err != nil {
				return fmt.Errorf("backfill checksum for migration %s: %w", version, err)
			}
			log.Printf("[migrate] backfilled checksum for legacy ledger row %s", version)
			continue
		}
		if !strings.EqualFold(ledger.Checksum, migration.Checksum) {
			return fmt.Errorf("migration %s checksum changed after application (ledger=%s file=%s)", version, ledger.Checksum, migration.Checksum)
		}
		if ledger.Filename != "" && ledger.Filename != migration.Filename {
			return fmt.Errorf("migration %s filename changed after application (ledger=%s file=%s)", version, ledger.Filename, migration.Filename)
		}
	}
	return nil
}

func applyStrictMigration(ctx context.Context, conn *sql.Conn, migration strictMigration) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", migration.Filename, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, stripOuterTransaction(migration.SQL)); err != nil {
		return fmt.Errorf("apply migration %s: %w", migration.Filename, err)
	}
	if err := recordMigration(ctx, tx, migration); err != nil {
		return fmt.Errorf("record migration %s: %w", migration.Filename, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %s: %w", migration.Filename, err)
	}
	log.Printf("[migrate] applied %s checksum=%s", migration.Filename, migration.Checksum[:12])
	return nil
}

func applyFreshBaseline(ctx context.Context, conn *sql.Conn, migrations []strictMigration) error {
	var baseline *strictMigration
	for i := range migrations {
		if migrations[i].Version == "000" {
			baseline = &migrations[i]
			break
		}
	}
	if baseline == nil {
		return fmt.Errorf("fresh database requires 000_baseline.sql")
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin baseline migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, stripOuterTransaction(baseline.SQL)); err != nil {
		return fmt.Errorf("apply %s: %w", baseline.Filename, err)
	}
	// The baseline is a reviewed schema snapshot through migration 039. Record
	// those historical files with their checksums without replaying their legacy
	// DDL/seed statements. Migrations 040+ execute normally so the canonical
	// baseline cannot silently drift from later schema changes.
	for _, migration := range migrations {
		if migration.Version == "000" || baselineIncludes(migration.Version) {
			if err := recordMigration(ctx, tx, migration); err != nil {
				return fmt.Errorf("record baseline-covered migration %s: %w", migration.Filename, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit baseline migration: %w", err)
	}
	log.Printf("[migrate] applied canonical baseline through version %s", baselineThroughVersion)
	return nil
}

func runMigrationsStrict(ctx context.Context, dsn string) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("open migration database: %w", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			log.Printf("[migrate] failed to close database handle: %v", closeErr)
		}
	}()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			log.Printf("[migrate] failed to close migration connection: %v", closeErr)
		}
	}()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrationAdvisoryLockKey); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	defer func() {
		if _, unlockErr := conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, migrationAdvisoryLockKey); unlockErr != nil {
			log.Printf("[migrate] failed to release advisory lock: %v", unlockErr)
		}
	}()

	if err := ensureMigrationLedger(ctx, conn); err != nil {
		return err
	}
	migrations, err := loadStrictMigrations(getEnv("MIGRATIONS_DIR", "./migrations"))
	if err != nil {
		return err
	}
	applied, err := readAppliedMigrations(ctx, conn)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		if err := applyFreshBaseline(ctx, conn, migrations); err != nil {
			return err
		}
		applied, err = readAppliedMigrations(ctx, conn)
		if err != nil {
			return err
		}
	}
	if err := verifyOrBackfillApplied(ctx, conn, migrations, applied); err != nil {
		return err
	}
	for _, migration := range migrations {
		// The canonical baseline is executable only for a truly fresh database.
		// Existing databases may predate the 000 ledger row while already containing
		// every baseline object; replaying it would fail on duplicate enum/table DDL.
		if migration.Version == "000" {
			continue
		}
		if _, exists := applied[migration.Version]; exists {
			continue
		}
		if isProductionLike() && isSeedMigration(migration.Filename) {
			log.Printf("[migrate] skipping non-production data migration %s", migration.Filename)
			continue
		}
		if err := applyStrictMigration(ctx, conn, migration); err != nil {
			return err
		}
	}
	log.Println("[migrate] schema is current and checksum-verified")
	return nil
}