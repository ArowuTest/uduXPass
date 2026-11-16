package postgres

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// ListRecipientReceipts is restricted to an existing delivery job identity.
// It returns no email address or signed ticket data.
func (r *deliveryJobRepository) ListRecipientReceipts(ctx context.Context, jobID uuid.UUID) (map[uuid.UUID]bool, error) {
	if jobID == uuid.Nil {
		return nil, fmt.Errorf("delivery job ID required")
	}
	ids := make([]uuid.UUID, 0)
	if err := r.db.SelectContext(ctx, &ids,
		"SELECT recipient_user_id FROM ticket_delivery_recipient_receipts WHERE job_id=$1", jobID); err != nil {
		return nil, fmt.Errorf("load recipient delivery receipts: %w", err)
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	return seen, nil
}

// RecordRecipientSent is invoked *after* the SMTP provider accepts the email.
// A current claim holder+attempt fence prevents stale workers recording false
// success after a job has been reclaimed. This is at-least-once delivery:
// SMTP success followed by process loss before this insert may cause a retry.
func (r *deliveryJobRepository) RecordRecipientSent(
	ctx context.Context, jobID, recipientID uuid.UUID, workerID string, attempt int, verifiedEmail string,
) error {
	workerID = strings.TrimSpace(workerID)
	verifiedEmail = strings.ToLower(strings.TrimSpace(verifiedEmail))
	if jobID == uuid.Nil || recipientID == uuid.Nil || workerID == "" || attempt < 1 ||
		verifiedEmail == "" || strings.ContainsAny(verifiedEmail, "\r\n") {
		return fmt.Errorf("invalid recipient delivery evidence")
	}
	digest := sha256.Sum256([]byte(verifiedEmail))
	result, err := r.db.ExecContext(ctx, `
        INSERT INTO ticket_delivery_recipient_receipts(job_id,recipient_user_id,address_sha256)
        SELECT j.id,$2,$3
          FROM delivery_jobs j
         WHERE j.id=$1 AND j.kind=$6
           AND j.status='processing' AND j.locked_by=$4 AND j.attempts=$5
        ON CONFLICT(job_id,recipient_user_id) DO NOTHING
    `, jobID, recipientID, digest[:], workerID, attempt, entities.DeliveryJobKindTicketEmail)
	if err != nil {
		return fmt.Errorf("persist recipient SMTP acceptance evidence: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("recipient acceptance rows affected: %w", err)
	}
	if affected == 1 {
		return nil
	}
	// Repeated receipt acknowledgement is safe; without a previous receipt,
	// zero rows means an expired/stolen lease or wrong worker/attempt.
	seen, err := r.ListRecipientReceipts(ctx, jobID)
	if err != nil {
		return err
	}
	if seen[recipientID] {
		return nil
	}
	return fmt.Errorf("recipient acceptance rejected: delivery claim has been superseded")
}
