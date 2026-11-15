//go:build integration

package main

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
)

func TestOrderReferenceUniqueCollisionRecoveryPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL not configured")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	orgID, eventID := uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(eventID.String(), "-", "")
	if _, err = db.ExecContext(ctx, "INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Order Code "+suffix[:8], "order-code-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Synthetic Venue','1 Test Way','Lagos','Nigeria',100)",
		eventID, orgID, "Code Test "+suffix[:8], "code-test-"+suffix[:12]); err != nil {
		t.Fatal(err)
	}

	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	first := entities.NewOrder(eventID.String(), "synthetic@uduxpass.test")
	first.Code = "UDX-" + strings.ToUpper(suffix[:8]) // Existing 8-hex-character references remain intact.
	if err := manager.Orders().Create(ctx, first); err != nil {
		t.Fatalf("insert old-form reference: %v", err)
	}
	second := entities.NewOrder(eventID.String(), "synthetic@uduxpass.test")
	second.Code = first.Code
	secondID, secondSecret := second.ID, second.Secret
	if err := manager.Orders().Create(ctx, second); err != nil {
		t.Fatalf("concurrent-safe code collision retry failed: %v", err)
	}
	if second.Code == first.Code || second.ID != secondID || second.Secret != secondSecret ||
		len(second.Code) != 16 || !strings.HasPrefix(second.Code, "UDX-") {
		t.Fatalf("regenerated reference invalid first=%s second=%s", first.Code, second.Code)
	}
	var original, regenerated string
	if err := db.QueryRowContext(ctx, "SELECT code FROM orders WHERE id=$1", first.ID).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT code FROM orders WHERE id=$1", second.ID).Scan(&regenerated); err != nil {
		t.Fatal(err)
	}
	if original != first.Code || regenerated != second.Code {
		t.Fatalf("DB Order identity changed old=%s new=%s", original, regenerated)
	}
}
