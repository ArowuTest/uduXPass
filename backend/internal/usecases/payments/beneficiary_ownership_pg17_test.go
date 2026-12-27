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
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/usecases/events"
	"github.com/uduxpass/backend/internal/usecases/orders"
	"github.com/uduxpass/backend/pkg/ticketjwt"
)

func TestVerifiedPurchaserBeneficiarySeparationAndRevokedIdentityPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(10)
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	var migrated bool
	if err := raw.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='078')").Scan(&migrated); err != nil || !migrated {
		t.Fatalf("strict beneficiary migration 078 missing: %v", err)
	}

	organizationID := uuid.New()
	unique := strings.ReplaceAll(organizationID.String(), "-", "")[:12]
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		organizationID, "Identity Test "+unique, "beneficiary-"+unique, unique+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	event := entities.NewEvent(organizationID, "Beneficiary Event "+unique, "beneficiary-event-"+unique,
		time.Now().UTC().Add(7*24*time.Hour), "Synthetic Venue", "1 Test Avenue", "Lagos", "Nigeria")
	if err := manager.Events().Create(ctx, event); err != nil {
		t.Fatal(err)
	}
	tier := entities.NewTicketTier(event.ID, "General Admission", 2500)
	if err := tier.SetQuota(12); err != nil {
		t.Fatal(err)
	}
	if err := manager.TicketTiers().Create(ctx, tier); err != nil {
		t.Fatal(err)
	}
	creator := events.NewEventService(manager.Events(), manager.Tours(), manager.Organizers(),
		manager.TicketTiers(), manager.UnitOfWork(), nil)
	if _, err := creator.PublishEvent(ctx, &events.PublishEventRequest{EventID: event.ID}); err != nil {
		t.Fatal(err)
	}

	buyer := entities.NewGoogleUser("buyer-"+unique+"@uduxpass.test", "Primary", "Purchaser")
	buyer.EmailVerified = true
	if err := manager.Users().Create(ctx, buyer); err != nil {
		t.Fatal(err)
	}
	guest := entities.NewGoogleUser("guest-"+unique+"@uduxpass.test", "Actual", "Attendee")
	guest.EmailVerified = true
	if err := manager.Users().Create(ctx, guest); err != nil {
		t.Fatal(err)
	}
	unverified := entities.NewGoogleUser("unverified-"+unique+"@uduxpass.test", "Wrong", "Person")
	unverified.EmailVerified = false
	if err := manager.Users().Create(ctx, unverified); err != nil {
		t.Fatal(err)
	}

	ordersSvc := orders.NewOrderService(manager.Orders(), manager.OrderLines(),
		manager.InventoryHolds(), manager.Events(), manager.TicketTiers(),
		manager.Users(), manager.UnitOfWork(), nil)
	makeReq := func(guestEmail string) *orders.CreateOrderRequest {
		return &orders.CreateOrderRequest{
			UserID: buyer.ID, EventID: event.ID,
			OrderLines: []orders.CreateOrderLineItem{{
				TicketTierID: tier.ID, Quantity: 2,
				Beneficiaries: []orders.BeneficiaryReference{
					{Self: true}, {Email: guestEmail},
				},
			}},
		}
	}
	if _, err := ordersSvc.CreateOrder(ctx, &orders.CreateOrderRequest{
		UserID: buyer.ID, EventID: event.ID,
		OrderLines: []orders.CreateOrderLineItem{{TicketTierID: tier.ID, Quantity: 2}},
	}); err == nil {
		t.Fatal("group purchaser silently became both attendees")
	}
	if _, err := ordersSvc.CreateOrder(ctx, makeReq(*unverified.Email)); err == nil {
		t.Fatal("unverified third-party email obtained an admission place")
	}

	orderResp, err := ordersSvc.CreateOrder(ctx, makeReq(*guest.Email))
	if err != nil {
		t.Fatalf("verified distinct attendee allocation rejected: %v", err)
	}
	if len(orderResp.OrderLines) != 1 {
		t.Fatal("expected one canonical OrderLine")
	}
	line := orderResp.OrderLines[0]
	alloc, err := manager.OrderLines().GetBeneficiariesByOrder(ctx, orderResp.Order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(alloc) != 2 || alloc[0].BeneficiaryUserID != buyer.ID ||
		alloc[1].BeneficiaryUserID != guest.ID ||
		alloc[0].BeneficiaryOrdinal != 1 || alloc[1].BeneficiaryOrdinal != 2 {
		t.Fatalf("persisted OrderLine attendee identity mismatch: %+v", alloc)
	}
	if orderResp.Order.UserID == nil || *orderResp.Order.UserID != buyer.ID {
		t.Fatal("payer identity was replaced by attendee")
	}
	// Even a faulty direct adapter must not associate an unverified user
	// with a newly declared commercial attendee contract. A separate
	// complimentary-allocation path intentionally permits OTP-pending users.
	unsafeLine := entities.NewOrderLine(orderResp.Order.ID, tier.ID, 1, tier.Price)
	if err := manager.OrderLines().Create(ctx, unsafeLine); err != nil {
		t.Fatal(err)
	}
	_, insertionError := raw.ExecContext(ctx, `
		INSERT INTO order_line_beneficiaries(order_line_id,beneficiary_ordinal,beneficiary_user_id)
		VALUES($1,1,$2)
	`, unsafeLine.ID, unverified.ID)
	var sourceError *pq.Error
	if !errors.As(insertionError, &sourceError) || sourceError.Code != "23514" ||
		sourceError.Constraint != "paid_beneficiary_verified_identity_required" {
		t.Fatalf("database allowed unverified paid-ticket recipient: %v", insertionError)
	}
	if err := manager.OrderLines().Delete(ctx, unsafeLine.ID); err != nil {
		t.Fatal(err)
	}

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ticketjwt.NewSignerFromPEM(string(pem.EncodeToMemory(
		&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)},
	)))
	if err != nil {
		t.Fatal(err)
	}
	svc := NewPaymentService(manager.Payments(), manager.Orders(), manager.OrderLines(),
		manager.Tickets(), manager.InventoryHolds(), manager.Events(), manager.Users(),
		nil, infraPaystackZero(), manager.UnitOfWork(), nil, signer, nil)
	payment := entities.NewPayment(orderResp.Order.ID, entities.PaymentMethodPaystack, orderResp.TotalAmount, "NGN")
	payment.SetProviderTransactionID("verified-beneficiary-" + uuid.New().String())
	if err := manager.Payments().Create(ctx, payment); err != nil {
		t.Fatal(err)
	}
	if _, _, minted, err := svc.completeVerifiedPayment(ctx, payment.ID,
		map[string]interface{}{"provider_verified_status": "success"}); err != nil || !minted {
		t.Fatalf("verified group payment did not mint full attendee-scoped ticket set: minted=%t err=%v", minted, err)
	}
	tickets, err := manager.Tickets().GetByOrder(ctx, orderResp.Order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != 2 {
		t.Fatalf("expected exactly two signed Tickets, got %d", len(tickets))
	}
	_, receiptLines, err := ordersSvc.GetOrderWithLines(ctx, orderResp.Order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result := orders.SummarizeIssuance(orderResp.Order.ID, receiptLines, tickets); !result.Complete || result.Quantity != 2 {
		t.Fatalf("mixed order did not confirm: %+v", result)
	}
	if orders.SummarizeIssuance(orderResp.Order.ID, receiptLines, tickets[:1]).Complete {
		t.Fatal("partial order confirmed")
	}
	byOrdinal := make(map[int]uuid.UUID)
	for _, ticket := range tickets {
		if ticket.BeneficiaryUserID == nil || ticket.BeneficiaryOrdinal == nil {
			t.Fatalf("paid Ticket silently dropped intended attendee %+v", ticket)
		}
		byOrdinal[*ticket.BeneficiaryOrdinal] = *ticket.BeneficiaryUserID
	}
	if byOrdinal[1] != buyer.ID || byOrdinal[2] != guest.ID {
		t.Fatalf("signed tickets assigned to wrong attendees: %+v", byOrdinal)
	}
	// Immutable ticket identity cannot be reassigned to the purchaser after
	// a signed QR has already been issued. Nor can the source mapping be
	// rewritten to frame a different attendee retroactively.
	assertImmutable := func(query, stringID string, constraint string) {
		t.Helper()
		_, err := raw.ExecContext(ctx, query, stringID)
		var pge *pq.Error
		if !errors.As(err, &pge) || pge.Code != "23514" || pge.Constraint != constraint {
			t.Fatalf("missing beneficiary immutability guard constraint=%s err=%v", constraint, err)
		}
	}
	assertImmutable(
		"UPDATE tickets SET beneficiary_user_id=NULL WHERE id=$1",
		tickets[0].ID.String(), "tickets_beneficiary_immutable",
	)
	assertImmutable(
		"UPDATE order_line_beneficiaries SET beneficiary_user_id=beneficiary_user_id WHERE order_line_id=$1",
		line.ID.String(), "order_line_beneficiaries_immutable",
	)
	// The metadata marker is the database's signal to enforce recipient
	// ownership. Removing or rewriting it after purchase must never turn a
	// new beneficiary-aware Order into an anonymous historical Order.
	assertImmutable(
		"UPDATE orders SET meta_info=meta_info-'beneficiary_contract_version' WHERE id=$1",
		orderResp.Order.ID.String(), "order_beneficiary_contract_immutable",
	)
	assertImmutable(
		"UPDATE orders SET meta_info=jsonb_set(meta_info,'{beneficiary_input_fingerprint}','\"forged\"') WHERE id=$1",
		orderResp.Order.ID.String(), "order_beneficiary_contract_immutable",
	)
	// Once the mapping is captured, neither quantity nor the parent Order
	// can change without invalidating the per-ticket attestation.
	assertImmutable(
		"UPDATE order_lines SET quantity=quantity+1 WHERE id=$1",
		line.ID.String(), "order_line_beneficiary_lineage_immutable",
	)
	// A direct or faulty issuance adapter cannot mint anonymous Tickets from
	// a new paid Order that explicitly opted into verified attendee mapping.
	var insertError error
	_, insertError = raw.ExecContext(ctx, `
		INSERT INTO tickets(id,order_line_id,order_id,serial_number,qr_code_data,status)
		VALUES($1,$2,$3,$4,$5,'active')
	`, uuid.New(), line.ID, orderResp.Order.ID, "TIX-ANON-"+uuid.New().String(),
		"anonymous-forbidden-"+uuid.New().String())
	var newTicketGuard *pq.Error
	if !errors.As(insertError, &newTicketGuard) ||
		newTicketGuard.Code != "23514" ||
		newTicketGuard.Constraint != "tickets_new_beneficiary_source_required" {
		t.Fatalf("M079 accepted an anonymous Ticket for an identified attendee Order: %v", insertError)
	}
	_, insertError = raw.ExecContext(ctx, `
		INSERT INTO order_line_beneficiaries(order_line_id,beneficiary_ordinal,beneficiary_user_id)
		VALUES($1,3,$2)
	`, line.ID, guest.ID)
	if !errors.As(insertError, &newTicketGuard) ||
		newTicketGuard.Code != "23514" ||
		newTicketGuard.Constraint != "beneficiary_assignment_after_issuance" {
		t.Fatalf("M079 allowed beneficiary changes after signed Ticket issuance: %v", insertError)
	}

	buyerTickets, _, err := manager.Tickets().GetByUser(ctx, buyer.ID, repositories.TicketFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 20},
	})
	if err != nil {
		t.Fatal(err)
	}
	guestTickets, _, err := manager.Tickets().GetByUser(ctx, guest.ID, repositories.TicketFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 20},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(buyerTickets) != 1 || len(guestTickets) != 1 ||
		*buyerTickets[0].BeneficiaryUserID != buyer.ID ||
		*guestTickets[0].BeneficiaryUserID != guest.ID ||
		guestTickets[0].CustomerEmail == nil || *guestTickets[0].CustomerEmail != *guest.Email {
		t.Fatalf("buyer/attendee private tickets leaked across users buyer=%d guest=%d",
			len(buyerTickets), len(guestTickets))
	}

	// Attendee's verified email is subsequently revoked BEFORE a second,
	// provider-verified settlement. This must park captured funds without
	// voiding or partially issuing unrelated attendee Tickets.
	second, err := ordersSvc.CreateOrder(ctx, makeReq(*guest.Email))
	if err != nil {
		t.Fatal(err)
	}
	secondPayment := entities.NewPayment(second.Order.ID, entities.PaymentMethodPaystack, second.TotalAmount, "NGN")
	secondPayment.SetProviderTransactionID("revoked-beneficiary-" + uuid.New().String())
	if err := manager.Payments().Create(ctx, secondPayment); err != nil {
		t.Fatal(err)
	}
	// This is a synthetic authority change performed through a transaction:
	// the payment-completion use case re-reads current User verification.
	if _, err := raw.ExecContext(ctx,
		"UPDATE users SET email_verified=false,phone_verified=false WHERE id=$1", guest.ID); err != nil {
		t.Fatal(err)
	}
	heldPayment, heldOrder, minted, err := svc.completeVerifiedPayment(ctx, secondPayment.ID,
		map[string]interface{}{"provider_verified_status": "success"})
	if err != nil {
		t.Fatal(err)
	}
	if minted || !heldPayment.ResolutionRequired ||
		heldPayment.Status != entities.PaymentStatusPending ||
		heldOrder.Status != entities.OrderStatusPending {
		t.Fatalf("recipient revoked after checkout bypassed captured-funds custody: payment=%+v order=%+v minted=%t",
			heldPayment, heldOrder, minted)
	}
	var issued int
	if err := raw.QueryRowContext(ctx,
		"SELECT count(*) FROM tickets WHERE order_id=$1", second.Order.ID).Scan(&issued); err != nil {
		t.Fatal(err)
	}
	if issued != 0 {
		t.Fatalf("revoked-recipient settlement minted %d Tickets", issued)
	}
	// A duplicate success signal cannot bypass manual financial resolution.
	if _, _, minted, err := svc.completeVerifiedPayment(ctx, secondPayment.ID,
		map[string]interface{}{"provider_verified_status": "success"}); err != nil || minted {
		t.Fatalf("replayed captured funds issued Tickets unexpectedly: minted=%t err=%v", minted, err)
	}
	// The source may become eligible again; only the explicit authorised
	// re-grant path can then allocate the original reserved inventory.
	if _, err := raw.ExecContext(ctx,
		"UPDATE users SET email_verified=true WHERE id=$1", guest.ID); err != nil {
		t.Fatal(err)
	}
	adminID := uuid.New()
	if err := svc.ResolveExpiredPayment(ctx, secondPayment.ID, ResolveActionRegrant,
		"Attendee reverified after captured funds review", &adminID); err != nil {
		t.Fatalf("authorised re-grant failed to preserve immutable attendee mapping: %v", err)
	}
	newTickets, err := manager.Tickets().GetByOrder(ctx, second.Order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(newTickets) != 2 || newTickets[0].BeneficiaryUserID == nil ||
		newTickets[1].BeneficiaryUserID == nil {
		t.Fatalf("re-grant omitted verified recipient identity: %+v", newTickets)
	}
	// Delivery workers must read every committed Ticket even after the
	// Organizer disables a public Event or tier. Public-discovery filtering
	// may not silently suppress recipients and mark an email job complete.
	if _, err := raw.ExecContext(ctx, "UPDATE ticket_tiers SET is_active=false WHERE id=$1", tier.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "UPDATE events SET is_active=false WHERE id=$1", event.ID); err != nil {
		t.Fatal(err)
	}
	history, err := manager.OrderLines().GetByOrderID(ctx, orderResp.Order.ID)
	if err != nil || len(history) != 1 || history[0].Quantity != 2 {
		t.Fatalf("historical quantity lost: %v", err)
	}
	allForDelivery, err := manager.Tickets().GetByOrderForDelivery(ctx, orderResp.Order.ID)
	if err != nil || len(allForDelivery) != 2 {
		t.Fatalf("privileged delivery silently omitted issued Tickets after public flags disabled: %d %v", len(allForDelivery), err)
	}
	_ = line
	t.Log("PG17 purchaser vs attendee separation, signed issued ticket ownership, revoked identity custody and supervised re-grant PASS")
}
