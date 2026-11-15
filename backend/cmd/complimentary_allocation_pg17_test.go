//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/usecases/comps"
	"github.com/uduxpass/backend/pkg/ticketjwt"
)

func TestComplimentaryAllocationConcurrentReplayPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not configured")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("strict migrations through 070: %v", err)
	}
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("strict migration second replay: %v", err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)
	orgID, eventID, tierID, adminID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(eventID.String(), "-", "")
	phone := "23480" + suffix[:8]

	if _, err := db.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Comp Test "+suffix[:8], "comp-pg17-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx,
		"INSERT INTO admin_users(id,email,password_hash,first_name,last_name,role,permissions,is_active,must_change_password) "+
			"VALUES($1,$2,'test-hash','Comp','Admin','super_admin','[]'::jsonb,true,false)",
		adminID, "comp-admin-"+suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Synthetic Venue','1 Test Way','Lagos','Nigeria',3)",
		eventID, orgID, "Comp Event "+suffix[:8], "comp-event-"+suffix[:12]); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx,
		"INSERT INTO ticket_tiers(id,event_id,name,price,quota,is_active,is_on_sale,sold,held_count) "+
			"VALUES($1,$2,'Complimentary',0,3,true,true,0,0)", tierID, eventID); err != nil {
		t.Fatal(err)
	}

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ticketjwt.NewSignerFromPEM(
		string(pem.EncodeToMemory(&pem.Block{
			Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privateKey),
		})),
	)
	if err != nil {
		t.Fatal(err)
	}

	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	service := comps.NewCompService(
		manager.Events(), manager.TicketTiers(), manager.UnitOfWork(),
		signer, nil, func(phone string) string { return phone },
	)
	req := &comps.AllocateRequest{
		EventID: eventID, TicketTierID: tierID, PhoneNumbers: []string{phone},
		AdminID: adminID, Note: "concurrency test",
	}
	responses := make(chan *comps.AllocateResponse, 2)
	failures := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response, err := service.AllocateFreeTickets(ctx, req)
			if err != nil {
				failures <- err
				return
			}
			responses <- response
		}()
	}
	wg.Wait()
	close(responses)
	close(failures)
	for e := range failures {
		t.Fatalf("unexpected comp allocation error: %v", e)
	}
	issued, skipped, failed := 0, 0, 0
	for response := range responses {
		t.Logf("concurrent allocation result: issued=%d skipped=%d failed=%d results=%+v", response.Issued, response.Skipped, response.Failed, response.Results)
		issued += response.Issued
		skipped += response.Skipped
		failed += response.Failed
	}
	if issued != 1 || skipped != 1 || failed != 0 {
		t.Fatalf("concurrent comp outcomes issued=%d skipped=%d failed=%d, want 1/1/0", issued, skipped, failed)
	}
	repeat, err := service.AllocateFreeTickets(ctx, req)
	if err != nil || repeat.Skipped != 1 || repeat.Issued != 0 {
		t.Fatalf("re-upload was not idempotent response=%+v err=%v", repeat, err)
	}
	var userID uuid.UUID
	var verified bool
	if err := db.QueryRowContext(ctx,
		"SELECT id,phone_verified FROM users WHERE phone=$1", phone).Scan(&userID, &verified); err != nil {
		t.Fatal(err)
	}
	if verified {
		t.Fatal("Admin allocation incorrectly verified recipient phone without OTP")
	}

	var orderID uuid.UUID
	if err := db.QueryRowContext(ctx,
		"SELECT order_id FROM complimentary_allocations WHERE event_id=$1 AND user_id=$2",
		eventID, userID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}

	var sold, held int
	var committed int64
	if err := db.QueryRowContext(ctx,
		"SELECT sold,held_count FROM ticket_tiers WHERE id=$1", tierID).Scan(&sold, &held); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT committed FROM uduxpass_event_capacity_authority WHERE event_id=$1", eventID).Scan(&committed); err != nil {
		t.Fatal(err)
	}
	if sold != 1 || held != 0 || committed != 1 {
		t.Fatalf("comp inventory over/under committed sold=%d held=%d event=%d", sold, held, committed)
	}

	var orderStatus string
	var isComp bool
	var issuer string
	var note string
	var paidAt, confirmedAt sql.NullTime
	if err := db.QueryRowContext(ctx,
		"SELECT status::text,COALESCE((meta_info->>'comp')::bool,false),meta_info->>'comp_issued_by',"+
			"meta_info->>'comp_note',paid_at,confirmed_at FROM orders WHERE id=$1", orderID).
		Scan(&orderStatus, &isComp, &issuer, &note, &paidAt, &confirmedAt); err != nil {
		t.Fatal(err)
	}
	if orderStatus != "paid" || !isComp || issuer != adminID.String() || note != "concurrency test" ||
		!paidAt.Valid || !confirmedAt.Valid {
		t.Fatalf("comp order audit incomplete status=%s comp=%v issuer=%s note=%s paid=%v confirmed=%v",
			orderStatus, isComp, issuer, note, paidAt.Valid, confirmedAt.Valid)
	}

	var ticketID uuid.UUID
	var qrData string
	var serial string
	if err := db.QueryRowContext(ctx,
		"SELECT id,qr_code_data,serial_number FROM tickets WHERE order_id=$1", orderID).
		Scan(&ticketID, &qrData, &serial); err != nil {
		t.Fatal(err)
	}
	claims, err := ticketjwt.NewVerifierFromSigner(signer).Verify(qrData)
	if err != nil || claims.TicketID != ticketID.String() ||
		claims.EventID != eventID.String() || claims.SerialNumber != serial {
		t.Fatalf("signed complimentary ticket proof invalid claims=%+v err=%v", claims, err)
	}

	var grantCount, ticketCount int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM complimentary_allocations WHERE event_id=$1 AND user_id=$2",
		eventID, userID).Scan(&grantCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM tickets WHERE order_id=$1", orderID).Scan(&ticketCount); err != nil {
		t.Fatal(err)
	}
	if grantCount != 1 || ticketCount != 1 {
		t.Fatalf("durable allocation counts grant=%d ticket=%d", grantCount, ticketCount)
	}

	// Regression: if the physical venue is now full, an attempted new grant
	// must roll back the recipient creation and unique allocation claim
	// alongside the failed capacity reservation. No orphaned entitlement.
	if _, err := db.ExecContext(ctx, "UPDATE events SET venue_capacity=1 WHERE id=$1", eventID); err != nil {
		t.Fatalf("set exact venue capacity for rollback proof: %v", err)
	}
	otherPhone := "23481" + suffix[:8]
	noCapacity, err := service.AllocateFreeTickets(ctx, &comps.AllocateRequest{
		EventID: eventID, TicketTierID: tierID, PhoneNumbers: []string{otherPhone},
		AdminID: adminID,
	})
	if err != nil || noCapacity.Failed != 1 || noCapacity.Issued != 0 {
		t.Fatalf("full venue must reject new comp grant: response=%+v err=%v", noCapacity, err)
	}
	var orphanUsers, orphanGrants int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE phone=$1", otherPhone).Scan(&orphanUsers); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM complimentary_allocations ca JOIN users u ON u.id=ca.user_id WHERE u.phone=$1", otherPhone,
	).Scan(&orphanGrants); err != nil {
		t.Fatal(err)
	}
	if orphanUsers != 0 || orphanGrants != 0 {
		t.Fatalf("failed capacity claim left orphaned user/grant user=%d claim=%d", orphanUsers, orphanGrants)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT committed FROM uduxpass_event_capacity_authority WHERE event_id=$1", eventID,
	).Scan(&committed); err != nil {
		t.Fatal(err)
	}
	if committed != 1 {
		t.Fatalf("failed comp grant altered committed venue inventory: got=%d", committed)
	}
	// This integration test deliberately runs only against an isolated
	// disposable PG17 database. The append-only allocation ledger forbids
	// DELETE by design; the entire test database is destroyed by the lab
	// harness after evidence capture, rather than bypassing audit triggers.
	t.Log(fmt.Sprintf("PG17 complimentary concurrent replay and rollback PASS event=%s user=%s", eventID, userID))
}
