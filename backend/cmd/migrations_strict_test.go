package main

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

func TestKnownLegacyLedgerVersionIsNarrowlyScoped(t *testing.T) {
	t.Parallel()
	if !isKnownLegacyLedgerVersion("add") || !isKnownLegacyLedgerVersion(" ADD ") {
		t.Fatal("historical add_categories ledger row must be recognized")
	}
	for _, unknown := range []string{"", "legacy", "053", "drop", "seed"} {
		if isKnownLegacyLedgerVersion(unknown) {
			t.Fatalf("unexpected legacy ledger allowance for %q", unknown)
		}
	}
}

func TestBaselineCutoff(t *testing.T) {
	t.Parallel()
	if !baselineIncludes("001") || !baselineIncludes("039") || baselineIncludes("040") || baselineIncludes("000") {
		t.Fatal("baseline cutoff must cover historical migrations 001..039 only")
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
