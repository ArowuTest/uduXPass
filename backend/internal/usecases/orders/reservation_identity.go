package orders

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

var reservationKeyPattern = regexp.MustCompile("^[A-Za-z0-9_-]{16,128}$")

// A client key is scoped to the authenticated actor, never to a shared cart.
// The primary key is the durable concurrency fence; the fingerprint prevents
// changed payloads from recovering a different reservation.
func reservationIdentity(req *CreateOrderRequest, lines []normalizedOrderLine) (uuid.UUID, string, error) {
	if req.IdempotencyKey == "" {
		return uuid.Nil, "", nil
	}
	if !reservationKeyPattern.MatchString(req.IdempotencyKey) {
		return uuid.Nil, "", entities.NewValidationError("Idempotency-Key", "use a 16-128 character URL-safe reservation key")
	}
	id := uuid.NewHash(sha256.New(), uuid.NameSpaceOID, []byte("uduxpass:reservation:v1:"+req.UserID.String()+":"+req.IdempotencyKey), 8)
	body, err := json.Marshal(struct {
		EventID   uuid.UUID
		Attendees string
		Customer  *CustomerInfo
	}{req.EventID, beneficiaryInputFingerprint(lines), req.CustomerInfo})
	if err != nil {
		return uuid.Nil, "", err
	}
	hash := sha256.Sum256(body)
	return id, hex.EncodeToString(hash[:]), nil
}

func (s *OrderService) recoverReservation(ctx context.Context, userID, id uuid.UUID, fingerprint string) (*CreateOrderResponse, error) {
	order, err := s.orderRepo.GetByID(ctx, id)
	if errors.Is(err, entities.ErrOrderNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if order == nil || order.UserID == nil || *order.UserID != userID || order.MetaInfo["reservation_request_fingerprint"] != fingerprint {
		return nil, entities.NewConflictError("reservation", "reservation key was already used for a different request", nil)
	}
	lines := make([]*entities.OrderLine, 0, len(order.OrderLines))
	for i := range order.OrderLines {
		lines = append(lines, &order.OrderLines[i])
	}
	return &CreateOrderResponse{Order: order, OrderLines: lines, TotalAmount: order.TotalAmount, ExpiresAt: order.ExpiresAt}, nil
}
