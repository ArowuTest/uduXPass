package scanner

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
//  1. active ticket -> redeemed
//  2. append ticket_validations audit row
//  3. increment scanner-session counters and revenue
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
	required []entities.ScannerPermission,
	manifestSessionID uuid.UUID,
) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, scannerAuthorityTimeout)
	defer cancel()
	provider, ok := s.repoManager.(unitOfWorkProvider)
	if !ok || provider.UnitOfWork() == nil {
		return 0, errors.New("scanner repository manager does not provide transactions")
	}

	tx, err := provider.UnitOfWork().Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin scanner validation transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// The scanner parent row, assignment and session are locked in that order.
	// Administrative revocation uses the same order, so admission and revocation
	// have one database serialization boundary across connections and instances.
	if _, err := lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, ticket.EventID, sessionID, required...); err != nil {
		return 0, err
	}
	var offlineSession *entities.ScannerSession
	if isOffline {
		session, err := tx.ScannerUsers().GetActiveSession(tx.Context(), scannerID)
		if err != nil {
			return 0, fmt.Errorf("load offline admission session lease: %w", err)
		}
		offlineSession = session
		if err := checkOfflineLease(session, manifestSessionID, occurredAt, time.Now()); err != nil {
			return 0, err
		}
	}

	// The parent lock serializes retries from the same scanner. Re-read the
	// receipt here because another request may have committed since preflight.
	if clientValidationID != nil && strings.TrimSpace(*clientValidationID) != "" {
		prior, err := tx.ScannerUsers().GetValidationByClientID(tx.Context(), *clientValidationID)
		if err != nil {
			return 0, fmt.Errorf("load committed scanner receipt: %w", err)
		}
		if prior != nil {
			if prior.ScannerID != scannerID || prior.SessionID != sessionID || prior.TicketID == nil || *prior.TicketID != ticket.ID {
				return 0, fmt.Errorf("%w: validation receipt belongs to another ticket or session", ErrScannerAuthorityDenied)
			}
			if prior.ValidationResult == "valid" {
				if isOffline {
					if err := checkOfflineLease(offlineSession, manifestSessionID, occurredAt, time.Now()); err != nil {
						return 0, err
					}
				}
				return 0, errValidationAlreadyApplied
			}
			return 0, fmt.Errorf("%w: validation receipt already recorded a different outcome", ErrScannerAuthorityDenied)
		}
	}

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
	if isOffline {
		if err := checkOfflineLease(offlineSession, manifestSessionID, occurredAt, time.Now()); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit scanner validation transaction: %w", err)
	}
	return revenue, nil
}

// A refusal must leave one audit row and one session increment, or neither.
// Recheck the active operator, assignment and session under the admission lock.
func (s *ScannerAuthService) commitRejectedValidation(ctx context.Context, eventID uuid.UUID, v *entities.TicketValidation, required []entities.ScannerPermission) error {
	provider, ok := s.repoManager.(unitOfWorkProvider)
	if !ok || provider.UnitOfWork() == nil {
		return errors.New("scanner repository manager does not provide transactions")
	}
	tx, err := provider.UnitOfWork().Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin rejected scanner validation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	repo := tx.ScannerUsers()
	if _, err := lockScannerAuthority(tx.Context(), repo, v.ScannerID, eventID, v.SessionID, required...); err != nil {
		return err
	}
	if err := repo.ValidateTicket(tx.Context(), v); err != nil {
		return fmt.Errorf("persist rejected scanner validation audit: %w", err)
	}
	if err := repo.UpdateSessionStats(tx.Context(), v.SessionID, 1, 0, 1, 0); err != nil {
		return fmt.Errorf("count rejected scanner validation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit rejected scanner validation: %w", err)
	}
	return nil
}
