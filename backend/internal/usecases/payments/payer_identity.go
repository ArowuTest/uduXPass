package payments

import (
	"github.com/uduxpass/backend/internal/domain/entities"
	"net/mail"
	"strings"
)

// authoritativePaymentCustomer separates buyer identity from the chosen MoMo wallet.
func authoritativePaymentCustomer(buyer *entities.User, method entities.PaymentMethod, phone string) (PaymentCustomerInfo, error) {
	if buyer == nil || !buyer.IsActive || (!buyer.EmailVerified && !buyer.PhoneVerified) {
		return PaymentCustomerInfo{}, entities.NewBusinessRuleError("payer_identity_required", "Verify your account before paying.", nil)
	}
	var info PaymentCustomerInfo
	if buyer.FirstName != nil {
		info.FirstName = *buyer.FirstName
	}
	if buyer.LastName != nil {
		info.LastName = *buyer.LastName
	}
	if buyer.EmailVerified && buyer.Email != nil {
		value := strings.TrimSpace(*buyer.Email)
		if address, err := mail.ParseAddress(value); err == nil && address.Address == value && len(value) <= 254 {
			info.Email = value
		}
	}
	switch method {
	case entities.PaymentMethodPaystack:
		if info.Email == "" {
			return PaymentCustomerInfo{}, entities.NewBusinessRuleError("payer_email_verification_required", "Add and verify your email in Profile before paying by card, or choose MTN MoMo if available.", nil)
		}
	case entities.PaymentMethodMoMo:
		info.Phone = strings.TrimSpace(phone)
		if info.Phone == "" || len(info.Phone) > 32 {
			return PaymentCustomerInfo{}, entities.NewValidationError("phone", "Enter a valid MoMo phone number.")
		}
	default:
		return PaymentCustomerInfo{}, entities.NewValidationError("payment_method", "unsupported payment method")
	}
	return info, nil
}
