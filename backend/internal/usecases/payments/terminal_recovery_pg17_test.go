//go:build integration

package payments

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	infraPayments "github.com/uduxpass/backend/internal/infrastructure/payments"
	"github.com/uduxpass/backend/pkg/ticketjwt"
)

func TestVerifiedTerminalCaptureAndRegrantPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(6)

	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ticketjwt.NewSignerFromPEM(string(pem.EncodeToMemory(
		&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privateKey)},
	)))
	if err != nil {
		t.Fatal(err)
	}
	svc := NewPaymentService(
		manager.Payments(), manager.Orders(), manager.OrderLines(),
		manager.Tickets(), manager.InventoryHolds(), manager.Events(), manager.Users(),
		nil, infraPaystackZero(), manager.UnitOfWork(), nil, signer, nil,
	)
	adminID, orgID, eventID, tierID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(eventID.String(), "-", "")
	if _, err := db.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Terminal Recovery "+suffix[:8], "terminal-recovery-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Recovery Venue','1 Test Way','Lagos','Nigeria',1)",
		eventID, orgID, "Terminal Event "+suffix[:8], "terminal-event-"+suffix[:12]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO ticket_tiers(id,event_id,name,price,quota,is_active,is_on_sale,sold,held_count) "+
			"VALUES($1,$2,'General Admission',2500,1,true,true,0,0)", tierID, eventID); err != nil {
		t.Fatal(err)
	}
	order := entities.NewOrder(eventID.String(), "recovery@uduxpass.test")
	order.TotalAmount = 2500
	tx, err := manager.UnitOfWork().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Orders().Create(tx.Context(), order); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.TicketTiers().AtomicClaimCapacity(tx.Context(), tierID, 1); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.OrderLines().Create(tx.Context(), entities.NewOrderLine(order.ID, tierID, 1, 2500)); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.InventoryHolds().Create(tx.Context(), entities.NewInventoryHold(order.ID, tierID, 1, time.Hour)); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	payment := entities.NewPayment(order.ID, entities.PaymentMethodPaystack, 2500, "NGN")
	payment.SetProviderTransactionID("test-provider-" + uuid.New().String())
	if err := payment.MarkFailed(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Payments().Create(ctx, payment); err != nil {
		t.Fatal(err)
	}

	// The settlement has been authoritatively verified by the provider before
	// invoking the internal completion transaction. Since a prior negative
	// webhook won, this MUST park captured funds and NOT mint a Ticket.
	stored, storedOrder, issued, err := svc.completeVerifiedPayment(ctx, payment.ID,
		map[string]interface{}{"status": "success", "verified_reference": *payment.ProviderTransactionID})
	if err != nil {
		t.Fatal(err)
	}
	if issued || stored.Status != entities.PaymentStatusFailed || !stored.ResolutionRequired ||
		storedOrder.Status != entities.OrderStatusPending {
		t.Fatalf("verified late settlement bypassed manual custody payment=%+v order=%+v issued=%t",
			stored, storedOrder, issued)
	}
	var tickets int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM tickets WHERE order_id=$1", order.ID).Scan(&tickets); err != nil {
		t.Fatal(err)
	}
	if tickets != 0 {
		t.Fatal("terminal capture unexpectedly minted tickets")
	}

	// Repeating provider success cannot change custody or duplicate admission.
	if _, _, issued, err = svc.completeVerifiedPayment(ctx, payment.ID,
		map[string]interface{}{"status": "success"}); err != nil || issued {
		t.Fatalf("repeat success violated captured-funds custody: issued=%t err=%v", issued, err)
	}
	// The same Event already has one real held seat. Explicit supervised
	// re-grant converts THAT hold, rather than attempting a second claim.
	if err := svc.ResolveExpiredPayment(ctx, payment.ID, ResolveActionRegrant, "verified re-grant", &adminID); err != nil {
		t.Fatalf("authorised re-grant of original hold failed: %v", err)
	}
	var paymentStatus, orderStatus string
	var resolution bool
	var sold, held int
	var committed int64
	if err := db.QueryRowContext(ctx,
		"SELECT status::text,resolution_required FROM payments WHERE id=$1", payment.ID).
		Scan(&paymentStatus, &resolution); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT status::text FROM orders WHERE id=$1", order.ID).Scan(&orderStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT sold,held_count FROM ticket_tiers WHERE id=$1", tierID).Scan(&sold, &held); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT committed FROM uduxpass_event_capacity_authority WHERE event_id=$1", eventID).Scan(&committed); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM tickets WHERE order_id=$1", order.ID).Scan(&tickets); err != nil {
		t.Fatal(err)
	}
	if paymentStatus != "completed" || orderStatus != "paid" || resolution || sold != 1 || held != 0 || committed != 1 || tickets != 1 {
		t.Fatalf("financial/re-grant ledger mismatch payment=%s order=%s custody=%t sold=%d held=%d committed=%d tickets=%d",
			paymentStatus, orderStatus, resolution, sold, held, committed, tickets)
	}
	if err := svc.ResolveExpiredPayment(ctx, payment.ID, ResolveActionRegrant, "duplicate", &adminID); err == nil {
		t.Fatal("second Admin re-grant was allowed to mint a second Ticket")
	}
	// A Paystack POST /refund can return pending/processing. The old synchronous
	// RefundOrder must be blocked rather than claiming that the buyer was paid.
	err = svc.RefundOrder(ctx, order.ID, "Refund provider verification required", &adminID)
	var refundGuard *entities.BusinessRuleError
	if !errors.As(err, &refundGuard) || refundGuard.Rule != "refund_finality_unavailable" {
		t.Fatalf("unsafe Paystack direct-refund entrypoint was not gated: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT status::text FROM orders WHERE id=$1",
		order.ID).Scan(&orderStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM tickets WHERE order_id=$1",
		order.ID).Scan(&tickets); err != nil {
		t.Fatal(err)
	}
	if orderStatus != "paid" || tickets != 1 {
		t.Fatalf("rejected Paystack refund mutated ticket finality order=%s tickets=%d", orderStatus, tickets)
	}

	// The original Event is now full. A second previously failed payment,
	// genuinely confirmed by its provider after Order expiry, must remain in
	// captured-funds custody when no inventory can be re-granted.
	expired := entities.NewOrder(eventID.String(), "expired@uduxpass.test")
	expired.Status = entities.OrderStatusExpired
	expired.TotalAmount = 2500
	if err := manager.Orders().Create(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if err := manager.OrderLines().Create(ctx, entities.NewOrderLine(expired.ID, tierID, 1, 2500)); err != nil {
		t.Fatal(err)
	}
	late := entities.NewPayment(expired.ID, entities.PaymentMethodPaystack, 2500, "NGN")
	late.SetProviderTransactionID("late-test-" + uuid.New().String())
	if err := late.MarkFailed(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Payments().Create(ctx, late); err != nil {
		t.Fatal(err)
	}
	lateState, lateOrder, lateIssued, err := svc.completeVerifiedPayment(ctx, late.ID,
		map[string]interface{}{"status": "success", "verified_reference": *late.ProviderTransactionID})
	if err != nil || lateIssued || !lateState.ResolutionRequired ||
		lateState.Status != entities.PaymentStatusFailed || lateOrder.Status != entities.OrderStatusExpired {
		t.Fatalf("expired captured funds did not enter custody: %+v %+v minted=%t err=%v", lateState, lateOrder, lateIssued, err)
	}
	if err := svc.ResolveExpiredPayment(ctx, late.ID, ResolveActionRegrant, "capacity blocked", &adminID); err == nil {
		t.Fatal("over-capacity Admin re-grant did not fail")
	}
	after, err := manager.Payments().GetByID(ctx, late.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ResolutionRequired || after.Status != entities.PaymentStatusFailed {
		t.Fatalf("failed capacity release lost captured-funds custody: %+v", after)
	}
	err = svc.ResolveExpiredPayment(ctx, late.ID, ResolveActionRefund,
		"Provider refund must verify processed state", &adminID)
	if !errors.As(err, &refundGuard) || refundGuard.Rule != "refund_finality_unavailable" {
		t.Fatalf("unsafe Paystack captured-funds refund entrypoint was not gated: %v", err)
	}
	after, err = manager.Payments().GetByID(ctx, late.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ResolutionRequired || after.Status != entities.PaymentStatusFailed {
		t.Fatalf("rejected Paystack refund lost financial custody: %+v", after)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM tickets WHERE order_id=$1",
		expired.ID).Scan(&tickets); err != nil {
		t.Fatal(err)
	}
	if tickets != 0 {
		t.Fatal("no-capacity resolution minted a ticket")
	}
	if err := db.QueryRowContext(ctx,
		"SELECT committed FROM uduxpass_event_capacity_authority WHERE event_id=$1",
		eventID).Scan(&committed); err != nil {
		t.Fatal(err)
	}
	if committed != 1 {
		t.Fatalf("failed re-grant modified venue commitment: got %d", committed)
	}
	t.Log(fmt.Sprintf("PG17 failed->verified->parked->Admin regrant and insufficient-capacity custody PASS payment=%s", payment.ID))
}

// The provider adapter is never invoked in this test. The internal payment
// completion is tested separately from authenticated external verification.
func infraPaystackZero() infraPayments.PaystackProvider {
	return *infraPayments.NewPaystackProvider("unused-test-key")
}
