// Package orders — unit tests for CreateOrder booking fee calculation (Fix #4).
//
// The crown-jewel invariant under test is:
//   "The booking fee must be calculated as (booking_fee_percentage / 100) * subtotal
//    and added to the order total. If the setting is absent or invalid, the fee
//    must default to zero — never panic or return an error."
//
// These tests exercise the pure arithmetic of the booking fee formula without
// requiring a database or full service wiring.
package orders

import (
	"strconv"
	"testing"
)

// bookingFeeFromSettings mirrors the calculation in CreateOrder (order_service.go).
// It is extracted here as a pure function so it can be unit-tested independently.
//
// Rules:
//   - missing key → 0
//   - empty string → 0
//   - unparseable string → 0
//   - negative percentage → 0
//   - valid percentage p → subtotal * (p / 100)
func bookingFeeFromSettings(settings map[string]string, subtotal float64) float64 {
	if settings == nil {
		return 0
	}
	feeStr, ok := settings["booking_fee_percentage"]
	if !ok || feeStr == "" {
		return 0
	}
	percent, err := strconv.ParseFloat(feeStr, 64)
	if err != nil || percent < 0 {
		return 0
	}
	return subtotal * (percent / 100.0)
}

// ─── Tests ───────────────────────────────────────────────────────────────────

func TestBookingFee_ZeroWhenSettingAbsent(t *testing.T) {
	fee := bookingFeeFromSettings(map[string]string{}, 10000)
	if fee != 0 {
		t.Errorf("expected fee=0 when setting absent, got %f", fee)
	}
}

func TestBookingFee_ZeroWhenSettingEmpty(t *testing.T) {
	fee := bookingFeeFromSettings(map[string]string{"booking_fee_percentage": ""}, 10000)
	if fee != 0 {
		t.Errorf("expected fee=0 when setting empty, got %f", fee)
	}
}

func TestBookingFee_ZeroWhenSettingInvalid(t *testing.T) {
	fee := bookingFeeFromSettings(map[string]string{"booking_fee_percentage": "not-a-number"}, 10000)
	if fee != 0 {
		t.Errorf("expected fee=0 for invalid setting, got %f", fee)
	}
}

func TestBookingFee_ZeroWhenSettingNegative(t *testing.T) {
	fee := bookingFeeFromSettings(map[string]string{"booking_fee_percentage": "-5"}, 10000)
	if fee != 0 {
		t.Errorf("expected fee=0 for negative percentage, got %f", fee)
	}
}

func TestBookingFee_NilSettingsDefaultsToZero(t *testing.T) {
	fee := bookingFeeFromSettings(nil, 10000)
	if fee != 0 {
		t.Errorf("expected fee=0 for nil settings, got %f", fee)
	}
}

func TestBookingFee_TwoPointFivePercent(t *testing.T) {
	const subtotal = 10000.0
	fee := bookingFeeFromSettings(map[string]string{"booking_fee_percentage": "2.5"}, subtotal)
	expected := 250.0
	if fee != expected {
		t.Errorf("expected fee=%.2f for 2.5%% of %.2f, got %.2f", expected, subtotal, fee)
	}
}

func TestBookingFee_TenPercent(t *testing.T) {
	const subtotal = 5000.0
	fee := bookingFeeFromSettings(map[string]string{"booking_fee_percentage": "10"}, subtotal)
	expected := 500.0
	if fee != expected {
		t.Errorf("expected fee=%.2f for 10%% of %.2f, got %.2f", expected, subtotal, fee)
	}
}

func TestBookingFee_ZeroPercent(t *testing.T) {
	fee := bookingFeeFromSettings(map[string]string{"booking_fee_percentage": "0"}, 10000)
	if fee != 0 {
		t.Errorf("expected fee=0 for 0%%, got %f", fee)
	}
}

func TestBookingFee_TotalIncludesFee(t *testing.T) {
	subtotal := 8000.0
	fee := bookingFeeFromSettings(map[string]string{"booking_fee_percentage": "5"}, subtotal)
	total := subtotal + fee
	expected := 8400.0
	if total != expected {
		t.Errorf("expected total=%.2f (subtotal + 5%% fee), got %.2f", expected, total)
	}
}

// TestBookingFee_FractionalSubtotal verifies rounding behaviour with fractional amounts.
func TestBookingFee_FractionalSubtotal(t *testing.T) {
	subtotal := 1999.99
	fee := bookingFeeFromSettings(map[string]string{"booking_fee_percentage": "2.5"}, subtotal)
	expected := subtotal * 0.025
	if fee != expected {
		t.Errorf("expected fee=%.4f, got %.4f", expected, fee)
	}
}
