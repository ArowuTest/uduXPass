package repositories

import (
	"context"

	"github.com/uduxpass/backend/internal/domain/entities"
)

// ManualPaymentConfirmationRepository writes immutable manual-payment audit
// evidence. Records are intentionally insert-only at the domain boundary.
type ManualPaymentConfirmationRepository interface {
	Create(ctx context.Context, confirmation *entities.ManualPaymentConfirmation) error
}
