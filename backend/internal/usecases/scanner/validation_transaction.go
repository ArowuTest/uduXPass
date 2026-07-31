package scanner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

// unitOfWorkProvider is implemented by the concrete database manager passed to
// NewScannerAuthService. Keeping the assertion local avoids widening the public
// RepositoryManager interface solely for this use case.
type unitOfWorkProvider interface {
	UnitOfWork() repositories.UnitOfWork
}

// commitSuccessfulValidation makes the three authoritative gate writes one
// atomic operation:
//   1. active ticket -> redeemed
//   2. append ticket_validations audit row
//   3. increment scanner-session counters and revenue
//
// Any failure rolls all three back. ErrTicketNotFound retains its existing
// meaning: another scanner won the concurrent redemption race.
func (s *ScannerAuthService) commitSuccessfulValidation(
	ctx context.Context,
	ticket *entities.Ticket,
	scannerID uuid.UUID,
	sessionID uuid.UUID,
	notes *string,
	occurredAt time.Time,
	isOffline bool,
	clientValidationID *string,
) (float64, error) {
	provider, ok := s.repoManager.(unitOfWorkProvider)
	if !ok || provider.UnitOfWork() == nil {
		return 0, errors.New("scanner repository manager does not provide transactions")
	}

	tx, err := provider.UnitOfWork().Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin scanner validation transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	redeemedBy := scannerID.String()
	if err := tx.Tickets().MarkRedeemed(tx.Context(), ticket.ID, redeemedBy); err != nil {
		return 0, err
	}

	var revenue float64
	if line, lineErr := tx.OrderLines().GetByID(tx.Context(), ticket.OrderLineID); lineErr == nil && line != nil {
		revenue = line.UnitPrice
	} else if lineErr != nil {
		return 0, fmt.Errorf("load redeemed ticket price: %w", lineErr)
	}

	ticketID := ticket.ID
	validation := &entities.TicketValidation{
		ID:                  uuid.New(),
		TicketID:            &ticketID,
		ScannerID:           scannerID,
		SessionID:           sessionID,
		ValidationResult:    "valid",
		ValidationTimestamp: occurredAt,
		Notes:               notes,
		IsOffline:           isOffline,
		ClientValidationID:  clientValidationID,
	}
	if err := tx.ScannerUsers().ValidateTicket(tx.Context(), validation); err != nil {
		return 0, fmt.Errorf("record ticket validation audit: %w", err)
	}
	if err := tx.ScannerUsers().UpdateSessionStats(tx.Context(), sessionID, 1, 1, 0, revenue); err != nil {
		return 0, fmt.Errorf("update scanner session statistics: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit scanner validation transaction: %w", err)
	}
	return revenue, nil
}
