package payments

import (
	"errors"
	"github.com/uduxpass/backend/internal/domain/entities"
	"testing"
)

func TestAuthoritativePaymentCustomer(t *testing.T) {
	email := "payer@example.test"
	buyer := &entities.User{IsActive: true, PhoneVerified: true, Email: &email}
	for _, tc := range []struct {
		name                                  string
		verified, active                      bool
		method                                entities.PaymentMethod
		phone, wantEmail, wantPhone, wantRule string
	}{
		{"phone-only card", false, true, entities.PaymentMethodPaystack, "", "", "", "payer_email_verification_required"},
		{"verified card", true, true, entities.PaymentMethodPaystack, "untrusted", email, "", ""},
		{"phone-only momo", false, true, entities.PaymentMethodMoMo, "2348012345678", "", "2348012345678", ""},
		{"verified momo alternate wallet", true, true, entities.PaymentMethodMoMo, "2348098765432", email, "2348098765432", ""},
		{"inactive", true, false, entities.PaymentMethodPaystack, "", "", "", "payer_identity_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buyer.EmailVerified = tc.verified
			buyer.IsActive = tc.active
			got, err := authoritativePaymentCustomer(buyer, tc.method, tc.phone)
			if tc.wantRule != "" {
				var rule *entities.BusinessRuleError
				if !errors.As(err, &rule) || rule.Rule != tc.wantRule {
					t.Fatalf("want %s, got %v", tc.wantRule, err)
				}
				return
			}
			if err != nil || got.Email != tc.wantEmail || got.Phone != tc.wantPhone {
				t.Fatalf("unexpected payer fields: %+v %v", got, err)
			}
		})
	}
}
