package delivery

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestVerifiedPurchaserEmailDeliveryCannotUseUnverifiedCheckoutEmail(t *testing.T) {
	payer := uuid.New()
	attacker := "unverified-destination@example.test"
	verified := "actual-purchaser@example.test"
	order := &entities.Order{UserID: &payer, CustomerEmail: &attacker}
	user := &entities.User{ID: payer, Email: &verified, EmailVerified: true, IsActive: true}
	copy, err := verifiedPurchaserTicketEmailOrder(order, user)
	if err != nil {
		t.Fatal(err)
	}
	if copy.CustomerEmail == nil || *copy.CustomerEmail != verified ||
		order.CustomerEmail == nil || *order.CustomerEmail != attacker {
		t.Fatal("email delivery trusted checkout-supplied address or mutated canonical receipt")
	}
	user.EmailVerified = false
	if _, err := verifiedPurchaserTicketEmailOrder(order, user); err == nil {
		t.Fatal("unverified purchaser email was allowed to receive signed admission token")
	}
	user.EmailVerified = true
	user.IsActive = false
	if _, err := verifiedPurchaserTicketEmailOrder(order, user); err == nil {
		t.Fatal("disabled purchaser account was allowed to receive signed ticket email")
	}
}

func TestTicketPDFBundleRejectsOtherAttendeesTokens(t *testing.T) {
	payer := uuid.New()
	guest := uuid.New()
	order := &entities.Order{UserID: &payer}
	buyerTicket := &entities.Ticket{BeneficiaryUserID: &payer}
	guestTicket := &entities.Ticket{BeneficiaryUserID: &guest}
	historical := &entities.Ticket{}
	if !ticketPDFBundleSafeForPurchaser(order, []*entities.Ticket{buyerTicket, historical}) {
		t.Fatal("legitimate purchaser/legacy ticket PDF bundle rejected")
	}
	if ticketPDFBundleSafeForPurchaser(order, []*entities.Ticket{buyerTicket, guestTicket}) {
		t.Fatal("purchaser would receive another verified attendee's signed admission token")
	}
	if ticketPDFBundleSafeForPurchaser(order, []*entities.Ticket{nil}) {
		t.Fatal("nil ticket allowed in outbound signed attachment bundle")
	}
	if ticketPDFBundleSafeForPurchaser(&entities.Order{}, []*entities.Ticket{guestTicket}) {
		t.Fatal("new beneficiary ticket without recipient identity leaked to payer email")
	}
	if !ticketPDFBundleSafeForPurchaser(&entities.Order{}, []*entities.Ticket{historical}) {
		t.Fatal("historical anonymous email delivery was unnecessarily rejected")
	}
}

func TestRetryDelayUsesBoundedExponentialBackoff(t *testing.T) {
	t.Parallel()

	cases := map[int]time.Duration{
		0:  time.Minute,
		1:  time.Minute,
		2:  2 * time.Minute,
		3:  4 * time.Minute,
		7:  64 * time.Minute,
		20: 64 * time.Minute,
	}
	for attempt, expected := range cases {
		if got := retryDelay(attempt); got != expected {
			t.Errorf("attempt %d: got %s, want %s", attempt, got, expected)
		}
	}
}

func TestSafeErrorBoundsPersistedMessage(t *testing.T) {
	t.Parallel()

	got := safeError(errors.New(strings.Repeat("x", 1500)))
	if len(got) != 1000 {
		t.Fatalf("got %d characters, want 1000", len(got))
	}
}
