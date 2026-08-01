package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"

	"github.com/google/uuid"
)

// claimWebhookReceipt atomically owns a new, failed, or abandoned provider
// event. A false result means another worker already owns it or completed it.
func (s *Server) claimWebhookReceipt(ctx context.Context, provider, eventKey, eventType string, body []byte) (uuid.UUID, bool, error) {
	digest := sha256.Sum256(body)
	id := uuid.New()
	query := `
		INSERT INTO webhook_receipts
			(id, provider, event_key, event_type, body_sha256, status, locked_until)
		VALUES ($1, $2, $3, $4, $5, 'processing', NOW() + INTERVAL '5 minutes')
		ON CONFLICT (provider, event_key) DO UPDATE SET
			status = 'processing', attempts = webhook_receipts.attempts + 1,
			locked_until = NOW() + INTERVAL '5 minutes', last_error = NULL,
			updated_at = NOW()
		WHERE webhook_receipts.status = 'failed'
		   OR (webhook_receipts.status = 'processing' AND webhook_receipts.locked_until < NOW())
		RETURNING id`
	var claimedID uuid.UUID
	err := s.dbManager.GetDB().GetContext(ctx, &claimedID, query, id, provider, eventKey, eventType, hex.EncodeToString(digest[:]))
	if err != nil {
		if err == sql.ErrNoRows {
			return uuid.Nil, false, nil
		}
		return uuid.Nil, false, err
	}
	return claimedID, true, nil
}

func (s *Server) finishWebhookReceipt(ctx context.Context, id uuid.UUID, processingErr error) {
	if id == uuid.Nil {
		return
	}
	if processingErr == nil {
		_, _ = s.dbManager.GetDB().ExecContext(ctx, `
			UPDATE webhook_receipts
			SET status = 'processed', processed_at = NOW(), locked_until = NULL, updated_at = NOW()
			WHERE id = $1`, id)
		return
	}
	message := processingErr.Error()
	if len(message) > 500 {
		message = message[:500]
	}
	_, _ = s.dbManager.GetDB().ExecContext(ctx, `
		UPDATE webhook_receipts
		SET status = 'failed', last_error = $2, locked_until = NULL, updated_at = NOW()
		WHERE id = $1`, id, message)
}
