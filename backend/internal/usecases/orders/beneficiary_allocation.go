package orders

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

// resolveLineBeneficiaries is part of the canonical Orders use case, not a
// second data-access architecture. Both verified identity locks and immutable
// recipient rows share the existing Order UnitOfWork.
//
// A multi-ticket purchase must explicitly choose the intended recipient of
// EACH place. The same verified user may own several places unless a separate
// Event policy prohibits it; no arbitrary one-person/one-ticket rule is hidden.
func resolveLineBeneficiaries(
	ctx context.Context, tx repositories.Transaction,
	payerID uuid.UUID, references []BeneficiaryReference,
) ([]uuid.UUID, error) {
	if tx == nil || payerID == uuid.Nil || len(references) == 0 {
		return nil, entities.NewValidationError("beneficiaries", "verified attendee declarations are required")
	}
	result := make([]uuid.UUID, 0, len(references))
	for i, ref := range references {
		var user *entities.User
		var err error
		if ref.Self && strings.TrimSpace(ref.Email) == "" {
			user, err = tx.Users().GetByIDForShare(ctx, payerID)
		} else if !ref.Self && strings.TrimSpace(ref.Email) != "" {
			user, err = tx.Users().GetByVerifiedEmailForShare(ctx, ref.Email)
		} else {
			return nil, entities.NewValidationError("beneficiaries",
				"every ticket must identify a single verified recipient")
		}
		if err != nil || user == nil {
			// Never reveal whether another person's email exists or is merely
			// unverified through the public checkout response.
			return nil, entities.NewValidationError("beneficiaries",
				fmt.Sprintf("ticket %d requires an active verified recipient account", i+1))
		}
		if !user.IsActive || (!user.EmailVerified && !user.PhoneVerified) {
			return nil, entities.NewValidationError("beneficiaries",
				fmt.Sprintf("ticket %d recipient identity is not verified", i+1))
		}
		if ref.Self && user.ID != payerID {
			return nil, entities.NewBusinessRuleError("beneficiary_source_mismatch",
				"checkout recipient differs from authenticated purchaser", nil)
		}
		if !ref.Self && (user.Email == nil || !user.EmailVerified ||
			!strings.EqualFold(strings.TrimSpace(*user.Email), strings.TrimSpace(ref.Email))) {
			return nil, entities.NewValidationError("beneficiaries",
				"declared attendee email must be verified on that account")
		}
		result = append(result, user.ID)
	}
	return result, nil
}

// beneficiaryInputFingerprint binds pending-checkout recovery to the exact
// original *declared* recipients, not merely Event/tier/quantity. Neither the
// raw recipient emails nor a buyer's private contact details need be returned
// to the browser after the Order has been created.
func beneficiaryInputFingerprint(lines []normalizedOrderLine) string {
	var canonical strings.Builder
	for _, line := range lines {
		canonical.WriteString(line.TicketTierID.String())
		canonical.WriteByte(':')
		canonical.WriteString(strconv.Itoa(line.Quantity))
		canonical.WriteByte(':')
		for _, ref := range line.Beneficiaries {
			if ref.Self {
				canonical.WriteString("self")
			} else {
				canonical.WriteString("email:")
				canonical.WriteString(strings.ToLower(strings.TrimSpace(ref.Email)))
			}
			canonical.WriteByte('|')
		}
		canonical.WriteByte(';')
	}
	sum := sha256.Sum256([]byte(canonical.String()))
	return hex.EncodeToString(sum[:])
}
