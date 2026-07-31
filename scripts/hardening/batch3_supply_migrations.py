#!/usr/bin/env python3
from pathlib import Path
import json
import re


def replace_once(path: str, old: str, new: str) -> None:
    p = Path(path)
    text = p.read_text()
    if old not in text:
        raise SystemExit(f"marker missing in {path}: {old[:100]!r}")
    p.write_text(text.replace(old, new, 1))


# ---------------------------------------------------------------------------
# Strict transactional/checksummed migrations.
# ---------------------------------------------------------------------------
main = Path("backend/cmd/main.go")
text = main.read_text()
pattern = re.compile(
    r"func runMigrationsCtx\(ctx context\.Context, dsn string\) error \{.*?\n\}\n\n// buildDSN",
    re.S,
)
replacement = """func runMigrationsCtx(ctx context.Context, dsn string) error {
	return runMigrationsStrict(ctx, dsn)
}

// buildDSN"""
text, count = pattern.subn(replacement, text, count=1)
if count != 1:
    raise SystemExit(f"could not replace runMigrationsCtx; matches={count}")
main.write_text(text)

Path("backend/cmd/migrations_strict.go").write_text(r'''package main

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

const baselineThroughVersion = "050"
const migrationAdvisoryLockKey int64 = 774615123400

var versionedMigrationPattern = regexp.MustCompile(`^([0-9]{3}[a-z]?)_.+\.sql$`)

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
	// The baseline is a reviewed schema snapshot through migration 050. Record
	// those historical files with their checksums without replaying their legacy
	// DDL/seed statements. Newer migrations still execute normally below.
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
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer conn.Close()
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
''')

Path("backend/cmd/migrations_strict_test.go").write_text(r'''package main

import (
	"strings"
	"testing"
)

func TestMigrationVersionRequiresVersionedFilename(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"001_initial.sql": "001",
		"001b_patch.sql":  "001b",
		"052_feature.sql": "052",
	}
	for filename, expected := range cases {
		version, ok := migrationVersion(filename)
		if !ok || version != expected {
			t.Fatalf("%s: expected %q, got %q ok=%v", filename, expected, version, ok)
		}
	}
	if _, ok := migrationVersion("add_categories.sql"); ok {
		t.Fatal("unversioned compatibility SQL must not be executable")
	}
}

func TestBaselineCutoff(t *testing.T) {
	t.Parallel()
	if !baselineIncludes("001") || !baselineIncludes("050") || baselineIncludes("051") || baselineIncludes("000") {
		t.Fatal("baseline cutoff must cover historical migrations 001..050 only")
	}
}

func TestStripOuterTransaction(t *testing.T) {
	t.Parallel()
	sql := "-- migration\nBEGIN;\nCREATE TABLE sample(id int);\nCOMMIT;\n"
	stripped := stripOuterTransaction([]byte(sql))
	if strings.Contains(strings.ToUpper(stripped), "BEGIN;") || strings.Contains(strings.ToUpper(stripped), "COMMIT;") {
		t.Fatalf("outer transaction wrapper was not removed: %q", stripped)
	}
	if !strings.Contains(stripped, "CREATE TABLE sample") {
		t.Fatal("migration body was removed")
	}
}

func TestMigrationChecksumIsStableAndSensitive(t *testing.T) {
	t.Parallel()
	one := migrationChecksum([]byte("SELECT 1;"))
	two := migrationChecksum([]byte("SELECT 1;"))
	three := migrationChecksum([]byte("SELECT 2;"))
	if one != two || one == three || len(one) != 64 {
		t.Fatalf("unexpected checksum behaviour: %q %q %q", one, two, three)
	}
}
''')

# ---------------------------------------------------------------------------
# File-based ticket signing keys so CI/secret mounts do not expose PEM contents.
# ---------------------------------------------------------------------------
ticket = Path("backend/pkg/ticketjwt/ticketjwt.go")
t = ticket.read_text()
old = '''// LoadFromEnv loads signer/verifier from standard environment variables.\n// TICKET_JWT_PRIVATE_KEY_PEM — required for signing (payment service)\n// TICKET_JWT_PUBLIC_KEY_PEM  — required for verification (scanner service)\nfunc LoadSignerFromEnv() (*Signer, error) {\n\tpem := os.Getenv("TICKET_JWT_PRIVATE_KEY_PEM")\n\tif pem == "" {\n\t\treturn nil, errors.New("ticketjwt: TICKET_JWT_PRIVATE_KEY_PEM environment variable not set")\n\t}\n\treturn NewSignerFromPEM(pem)\n}\n\nfunc LoadVerifierFromEnv() (*Verifier, error) {\n\tpemStr := os.Getenv("TICKET_JWT_PUBLIC_KEY_PEM")\n\tif pemStr == "" {\n\t\treturn nil, errors.New("ticketjwt: TICKET_JWT_PUBLIC_KEY_PEM environment variable not set")\n\t}\n\treturn NewVerifierFromPEM(pemStr)\n}\n'''
new = '''// LoadFromEnv accepts either an inline PEM or a mounted secret file. File-based\n// keys are preferred in CI and production because process environments and step\n// diagnostics can expose multiline values.\nfunc loadPEMSecret(valueEnv, fileEnv string) (string, error) {\n\tif value := strings.TrimSpace(os.Getenv(valueEnv)); value != "" {\n\t\treturn value, nil\n\t}\n\tpath := strings.TrimSpace(os.Getenv(fileEnv))\n\tif path == "" {\n\t\treturn "", fmt.Errorf("ticketjwt: configure %s or %s", valueEnv, fileEnv)\n\t}\n\tcontents, err := os.ReadFile(path)\n\tif err != nil {\n\t\treturn "", fmt.Errorf("ticketjwt: read %s: %w", fileEnv, err)\n\t}\n\tif len(contents) == 0 {\n\t\treturn "", fmt.Errorf("ticketjwt: %s points to an empty file", fileEnv)\n\t}\n\treturn string(contents), nil\n}\n\nfunc LoadSignerFromEnv() (*Signer, error) {\n\tpemStr, err := loadPEMSecret("TICKET_JWT_PRIVATE_KEY_PEM", "TICKET_JWT_PRIVATE_KEY_FILE")\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\treturn NewSignerFromPEM(pemStr)\n}\n\nfunc LoadVerifierFromEnv() (*Verifier, error) {\n\tpemStr, err := loadPEMSecret("TICKET_JWT_PUBLIC_KEY_PEM", "TICKET_JWT_PUBLIC_KEY_FILE")\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\treturn NewVerifierFromPEM(pemStr)\n}\n'''
if old not in t:
    raise SystemExit("ticket key loader marker missing")
ticket.write_text(t.replace(old, new, 1))

Path("backend/pkg/ticketjwt/env_loader_test.go").write_text(r'''package ticketjwt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSignerFromProtectedFile(t *testing.T) {
	privatePEM, _, err := GenerateKeyPair(2048)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ticket-signing.pem")
	if err := os.WriteFile(path, []byte(privatePEM), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TICKET_JWT_PRIVATE_KEY_PEM", "")
	t.Setenv("TICKET_JWT_PRIVATE_KEY_FILE", path)
	if _, err := LoadSignerFromEnv(); err != nil {
		t.Fatalf("file-backed signer failed: %v", err)
	}
}

func TestInlineKeyTakesPrecedence(t *testing.T) {
	privatePEM, _, err := GenerateKeyPair(2048)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TICKET_JWT_PRIVATE_KEY_PEM", privatePEM)
	t.Setenv("TICKET_JWT_PRIVATE_KEY_FILE", "/does/not/exist")
	if _, err := LoadSignerFromEnv(); err != nil {
		t.Fatalf("inline signer failed: %v", err)
	}
}
''')

# Production guard accepts mounted ticket key files as alternatives to inline PEM.
guard = Path("backend/cmd/production_guard.go")
g = guard.read_text()
old = '''\trequire("DATABASE_URL")\n\tprivateKey := require("TICKET_JWT_PRIVATE_KEY_PEM")\n\tif privateKey != "" && !strings.Contains(privateKey, "BEGIN") {\n\t\terrors = append(errors, "TICKET_JWT_PRIVATE_KEY_PEM is not a PEM key")\n\t}\n\tpublicKey := require("TICKET_JWT_PUBLIC_KEY_PEM")\n\tif publicKey != "" && !strings.Contains(publicKey, "BEGIN") {\n\t\terrors = append(errors, "TICKET_JWT_PUBLIC_KEY_PEM is not a PEM key")\n\t}\n'''
new = '''\trequire("DATABASE_URL")\n\tprivateKey := strings.TrimSpace(getenv("TICKET_JWT_PRIVATE_KEY_PEM"))\n\tprivateKeyFile := strings.TrimSpace(getenv("TICKET_JWT_PRIVATE_KEY_FILE"))\n\tif privateKey == "" && privateKeyFile == "" {\n\t\terrors = append(errors, "TICKET_JWT_PRIVATE_KEY_PEM or TICKET_JWT_PRIVATE_KEY_FILE must be configured")\n\t}\n\tif privateKey != "" && !strings.Contains(privateKey, "BEGIN") {\n\t\terrors = append(errors, "TICKET_JWT_PRIVATE_KEY_PEM is not a PEM key")\n\t}\n\tpublicKey := strings.TrimSpace(getenv("TICKET_JWT_PUBLIC_KEY_PEM"))\n\tpublicKeyFile := strings.TrimSpace(getenv("TICKET_JWT_PUBLIC_KEY_FILE"))\n\tif publicKey == "" && publicKeyFile == "" {\n\t\terrors = append(errors, "TICKET_JWT_PUBLIC_KEY_PEM or TICKET_JWT_PUBLIC_KEY_FILE must be configured")\n\t}\n\tif publicKey != "" && !strings.Contains(publicKey, "BEGIN") {\n\t\terrors = append(errors, "TICKET_JWT_PUBLIC_KEY_PEM is not a PEM key")\n\t}\n'''
if old not in g:
    raise SystemExit("production key guard marker missing")
guard.write_text(g.replace(old, new, 1))

# Update actionable error messages and environment documentation.
for path in ["backend/internal/interfaces/http/server/server.go", "backend/internal/usecases/payments/payment_service.go"]:
    p = Path(path)
    s = p.read_text().replace("TICKET_JWT_PRIVATE_KEY_PEM not set or invalid", "ticket signing key not set or invalid (configure TICKET_JWT_PRIVATE_KEY_PEM or TICKET_JWT_PRIVATE_KEY_FILE)")
    s = s.replace("set TICKET_JWT_PRIVATE_KEY_PEM", "set TICKET_JWT_PRIVATE_KEY_PEM or TICKET_JWT_PRIVATE_KEY_FILE")
    p.write_text(s)

env_example = Path("backend/.env.example")
env_text = env_example.read_text()
if "TICKET_JWT_PRIVATE_KEY_FILE" not in env_text:
    env_text = env_text.replace(
        "TICKET_JWT_PRIVATE_KEY_PEM=",
        "# Prefer mounted files in CI/production; inline PEM remains supported.\nTICKET_JWT_PRIVATE_KEY_FILE=\nTICKET_JWT_PUBLIC_KEY_FILE=\nTICKET_JWT_PRIVATE_KEY_PEM=",
        1,
    )
if "MIGRATION_BACKFILL_CHECKSUMS" not in env_text:
    env_text += "\n# One controlled deployment only when upgrading an old schema_migrations ledger.\nMIGRATION_BACKFILL_CHECKSUMS=false\n"
env_example.write_text(env_text)

# ---------------------------------------------------------------------------
# Next.js nonce CSP and v16 proxy convention.
# ---------------------------------------------------------------------------
config = Path("uduxpass-web/next.config.ts")
c = config.read_text()
c = re.sub(
    r'''\n\s*\{\n\s*key: "Content-Security-Policy",\n\s*value: \[.*?\]\.join\("; "\),\n\s*\},''',
    "",
    c,
    count=1,
    flags=re.S,
)
config.write_text(c)

Path("uduxpass-web/src/proxy.ts").write_text(r'''import { NextRequest, NextResponse } from "next/server";

function buildContentSecurityPolicy(nonce: string): string {
  const development = process.env.NODE_ENV !== "production";
  return [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${development ? " 'unsafe-eval'" : ""} https://accounts.google.com`,
    `style-src 'self' 'nonce-${nonce}' https://fonts.googleapis.com https://accounts.google.com`,
    // React component libraries still use style attributes. This exception is
    // deliberately scoped to attributes; script execution has no unsafe-inline.
    "style-src-attr 'unsafe-inline'",
    "font-src 'self' https://fonts.gstatic.com",
    "img-src 'self' data: blob: https://images.unsplash.com https://res.cloudinary.com https://storage.googleapis.com https://*.googleusercontent.com https://accounts.google.com",
    "connect-src 'self' https://uduxpass-api.onrender.com https://api.uduxpass.com https://*.paystack.com wss://uduxpass-api.onrender.com wss://api.uduxpass.com https://accounts.google.com",
    "frame-src https://checkout.paystack.com https://maps.google.com https://www.google.com https://www.youtube.com https://www.youtube-nocookie.com https://player.vimeo.com https://accounts.google.com",
    "media-src 'none'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self' https://checkout.paystack.com",
    "frame-ancestors 'none'",
    "upgrade-insecure-requests",
  ].join("; ");
}

export function proxy(request: NextRequest) {
  const nonce = btoa(crypto.randomUUID());
  const requestId = request.headers.get("x-request-id") ?? crypto.randomUUID();
  const csp = buildContentSecurityPolicy(nonce);
  const requestHeaders = new Headers(request.headers);
  requestHeaders.set("x-nonce", nonce);
  requestHeaders.set("x-request-id", requestId);
  requestHeaders.set("Content-Security-Policy", csp);

  const response = NextResponse.next({ request: { headers: requestHeaders } });
  response.headers.set("Content-Security-Policy", csp);
  response.headers.set("x-request-id", requestId);
  return response;
}

export const config = {
  matcher: [
    { source: "/((?!api|_next/static|_next/image|favicon.ico).*)", missing: [
      { type: "header", key: "next-router-prefetch" },
      { type: "header", key: "purpose", value: "prefetch" },
    ] },
  ],
};
''')
legacy_middleware = Path("uduxpass-web/src/middleware.ts")
if legacy_middleware.exists():
    legacy_middleware.unlink()

# Pin secure package versions; workflow regenerates lockfiles.
web_pkg = Path("uduxpass-web/package.json")
web = json.loads(web_pkg.read_text())
web["dependencies"]["next"] = "16.2.12"
web["devDependencies"]["eslint-config-next"] = "16.2.12"
web_pkg.write_text(json.dumps(web, indent=2) + "\n")

scanner_pkg = Path("uduxpass-scanner-app/package.json")
scanner = json.loads(scanner_pkg.read_text())
scanner["dependencies"]["axios"] = "1.19.0"
scanner["dependencies"]["express"] = "4.22.2"
scanner["dependencies"]["streamdown"] = "2.5.0"
scanner_pkg.write_text(json.dumps(scanner, indent=2) + "\n")

print("batch 3 hardening codemod applied")
