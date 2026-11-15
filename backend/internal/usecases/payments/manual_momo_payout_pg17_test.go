//go:build integration

package payments

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
)

func TestManualMoMoRefundRequestDoesNotPretendPayoutPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='072')").Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("required strict migration 072 was not applied")
	}
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	adminID, orgID, eventID, tierID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(eventID.String(), "-", "")
	if _, err := db.ExecContext(ctx,
		"INSERT INTO admin_users(id,email,password_hash,first_name,last_name,role,permissions,is_active,must_change_password) "+
			"VALUES($1,$2,'test-hash','MoMo','Admin','super_admin','[]'::jsonb,true,false)",
		adminID, "momo-refund-"+suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "MoMo Refund "+suffix[:8], "momo-refund-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Synthetic Venue','1 Test Way','Lagos','Nigeria',1)",
		eventID, orgID, "MoMo Refund Event "+suffix[:8], "momo-refund-event-"+suffix[:12]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO ticket_tiers(id,event_id,name,price,quota,is_active,is_on_sale,sold,held_count) "+
			"VALUES($1,$2,'General Admission',2500,1,true,true,1,0)",
		tierID, eventID); err != nil {
		t.Fatal(err)
	}
	order := entities.NewOrder(eventID.String(), "momo-refund@uduxpass.test")
	order.TotalAmount = 2500
	order.MarkPaid()
	if err := manager.Orders().Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	line := entities.NewOrderLine(order.ID, tierID, 1, 2500)
	if err := manager.OrderLines().Create(ctx, line); err != nil {
		t.Fatal(err)
	}
	ticketID := uuid.New()
	if _, err := db.ExecContext(ctx,
		"INSERT INTO tickets(id,order_line_id,serial_number,qr_code_data,status,order_id,ticket_tier_id) "+
			"VALUES($1,$2,$3,$4,'active',$5,$6)",
		ticketID, line.ID, "TIX-MOMO-"+ticketID.String()[:9], "synthetic-momo-"+ticketID.String(), order.ID, tierID); err != nil {
		t.Fatal(err)
	}
	payment := entities.NewPayment(order.ID, entities.PaymentMethodMoMo, 2500, "NGN")
	payment.SetProviderTransactionID(uuid.New().String())
	if err := payment.MarkCompleted(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Payments().Create(ctx, payment); err != nil {
		t.Fatal(err)
	}
	svc := NewPaymentService(manager.Payments(), manager.Orders(), manager.OrderLines(),
		manager.Tickets(), manager.InventoryHolds(), manager.Events(), manager.Users(),
		nil, infraPaystackZero(), manager.UnitOfWork(), nil, nil, nil)

	err = svc.RefundOrder(ctx, order.ID, "Customer requested refund after cancellation", &adminID)
	var business *entities.BusinessRuleError
	if !errors.As(err, &business) || business.Rule != "manual_payout_pending" {
		t.Fatalf("external refund wrongly reported final success: %v", err)
	}
	for i := 0; i < 2; i++ {
		err = svc.RefundOrder(ctx, order.ID, "Customer requested refund after cancellation", &adminID)
		if !errors.As(err, &business) || business.Rule != "manual_payout_pending" {
			t.Fatalf("idempotent manual payout retry %d: %v", i, err)
		}
	}
	var orderStatus, paymentStatus, ticketStatus string
	var resolution bool
	var refundedAt sql.NullTime
	var count int
	if err := db.QueryRowContext(ctx,
		"SELECT status::text,resolution_required,refunded_at FROM payments WHERE id=$1", payment.ID).
		Scan(&paymentStatus, &resolution, &refundedAt); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT status::text FROM orders WHERE id=$1", order.ID).Scan(&orderStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT status::text FROM tickets WHERE id=$1", ticketID).Scan(&ticketStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM payment_manual_payout_requests WHERE payment_id=$1 AND order_id=$2 AND requested_by=$3",
		payment.ID, order.ID, adminID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	var committed int64
	if err := db.QueryRowContext(ctx,
		"SELECT committed FROM uduxpass_event_capacity_authority WHERE event_id=$1", eventID).Scan(&committed); err != nil {
		t.Fatal(err)
	}
	if paymentStatus != "completed" || orderStatus != "paid" || ticketStatus != "active" ||
		!resolution || refundedAt.Valid || count != 1 || committed != 1 {
		t.Fatalf("falsely finalized refund payment=%s order=%s ticket=%s payoutPending=%t refundedAt=%v requests=%d event=%d",
			paymentStatus, orderStatus, ticketStatus, resolution, refundedAt.Valid, count, committed)
	}
	// An Admin cannot rewrite a payout request to claim money has moved.
	if _, err := db.ExecContext(ctx,
		"UPDATE payment_manual_payout_requests SET reason='forged bank payout completed' WHERE payment_id=$1", payment.ID,
	); err == nil {
		t.Fatal("append-only manual payout request allowed mutation")
	} else {
		var pgErr *pq.Error
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.Constraint != "payment_manual_payout_requests_immutable" {
			t.Fatalf("unexpected immutable financial audit rejection: %v", err)
		}
	}

	// Provider funds captured after an expired Order must use the same unique
	// manual payout custody ledger, without re-granting any ticket capacity.
	expired := entities.NewOrder(eventID.String(), "late-momo@uduxpass.test")
	expired.Status = entities.OrderStatusExpired
	expired.TotalAmount = 2500
	if err := manager.Orders().Create(ctx, expired); err != nil {
		t.Fatal(err)
	}
	latePayment := entities.NewPayment(expired.ID, entities.PaymentMethodMoMo, 2500, "NGN")
	latePayment.SetProviderTransactionID(uuid.New().String())
	if err := latePayment.MarkFailed(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Payments().Create(ctx, latePayment); err != nil {
		t.Fatal(err)
	}
	// Real provider reconciliation always reloads the persisted Payment,
	// including DB-initialized non-null JSONB evidence, before marking custody.
	storedLate, err := manager.Payments().GetByID(ctx, latePayment.ID)
	if err != nil {
		t.Fatal(err)
	}
	storedLate.MarkResolutionRequired("provider confirmed captured funds after expiration")
	storedLate.UpdateProviderResponse(map[string]interface{}{"verified_status": "success"})
	if err := manager.Payments().Update(ctx, storedLate); err != nil {
		t.Fatal(err)
	}
	err = svc.ResolveExpiredPayment(ctx, latePayment.ID, ResolveActionRefund,
		"Refund verified after Order expiry", &adminID)
	if !errors.As(err, &business) || business.Rule != "manual_payout_pending" {
		t.Fatalf("late MoMo capture falsely finalized payout: %v", err)
	}
	var lateStatus string
	if err := db.QueryRowContext(ctx,
		"SELECT status::text,resolution_required,refunded_at FROM payments WHERE id=$1", latePayment.ID,
	).Scan(&lateStatus, &resolution, &refundedAt); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM payment_manual_payout_requests WHERE payment_id=$1", latePayment.ID,
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if lateStatus != "failed" || !resolution || refundedAt.Valid || count != 1 {
		t.Fatalf("late capture lost custody: status=%s pending=%t refunded=%v requests=%d",
			lateStatus, resolution, refundedAt.Valid, count)
	}
	t.Log("PG17 manual MoMo refund and late captured-funds resolution retained custody with one immutable request each")
}
