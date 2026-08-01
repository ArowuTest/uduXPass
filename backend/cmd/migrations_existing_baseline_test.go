package main

import (
	"os"
	"strings"
	"testing"
)

// The canonical 000 snapshot is destructive when replayed over a populated
// database: enum and table definitions already exist. This regression contract
// keeps the original baseline-squash invariant explicit—000 runs only when the
// migration ledger is genuinely empty; incremental planning must always exclude
// it for an existing ledger, even when that legacy ledger has no 000 row.
func TestExistingDatabaseIncrementalPathSkipsCanonicalBaseline(t *testing.T) {
	t.Parallel()

	source, err := os.ReadFile("migrations_strict.go")
	if err != nil {
		t.Fatalf("read migration runner: %v", err)
	}

	body := string(source)
	verification := "if err := verifyOrBackfillApplied(ctx, conn, migrations, applied); err != nil"
	guard := "if migration.Version == \"000\" {\n\t\t\tcontinue\n\t\t}"
	verifyAt := strings.Index(body, verification)
	guardAt := strings.Index(body, guard)
	if verifyAt < 0 || guardAt < 0 || guardAt < verifyAt {
		t.Fatal("incremental migration loop must exclude 000_baseline.sql after existing-ledger verification")
	}
}
