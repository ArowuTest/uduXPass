package payments

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

// beneficiaryTicketPlan verifies every immutable attendee allocation before
// the provider-verified payment can transition to completed or generate ANY
// signed Ticket. It rechecks current User verification under PostgreSQL row
// locks, then returns a deterministic per-line ordinal map.
//
// Legacy Orders whose checkout predates the beneficiary contract remain
// compatible (Ticket.BeneficiaryUserID nil, historical purchaser access).
// Any new Order with missing/partial declarations is held for financial review
// rather than guessing that the purchaser is every attendee.
func beneficiaryTicketPlan(
	ctx context.Context, tx repositories.Transaction, order *entities.Order,
) (map[uuid.UUID][]*entities.OrderLineBeneficiary, error) {
	if tx == nil || order == nil || order.ID == uuid.Nil {
		return nil, entities.ErrInvalidInput
	}
	entries, err := tx.OrderLines().GetBeneficiariesByOrder(ctx, order.ID)
	if err != nil {
		return nil, fmt.Errorf("read immutable attendee source: %w", err)
	}
	_, contract := order.MetaInfo["beneficiary_contract_version"]
	if len(entries) == 0 && !contract {
		return nil, nil // genuine historical Order (never converted in place)
	}
	lines, err := tx.OrderLines().GetByOrder(ctx, order.ID)
	if err != nil {
		return nil, fmt.Errorf("read OrderLine quantities for attendee verification: %w", err)
	}
	if len(lines) == 0 || len(entries) == 0 {
		return nil, entities.NewBusinessRuleError("beneficiary_source_missing",
			"new Order has no complete immutable verified attendee declarations", nil)
	}
	plan := make(map[uuid.UUID][]*entities.OrderLineBeneficiary, len(lines))
	quantities := make(map[uuid.UUID]int, len(lines))
	for _, line := range lines {
		if line == nil || line.ID == uuid.Nil || line.Quantity < 1 {
			return nil, entities.NewBusinessRuleError("beneficiary_source_invalid",
				"Order has invalid attendee/quantity lineage", nil)
		}
		quantities[line.ID] = line.Quantity
		plan[line.ID] = make([]*entities.OrderLineBeneficiary, line.Quantity)
	}
	userIDs := make(map[uuid.UUID]struct{})
	for _, entry := range entries {
		if entry == nil || entry.OrderLineID == uuid.Nil || entry.BeneficiaryUserID == uuid.Nil {
			return nil, entities.NewBusinessRuleError("beneficiary_source_invalid",
				"Order recipient identity is missing", nil)
		}
		quantity, exists := quantities[entry.OrderLineID]
		if !exists || entry.BeneficiaryOrdinal < 1 || entry.BeneficiaryOrdinal > quantity ||
			plan[entry.OrderLineID][entry.BeneficiaryOrdinal-1] != nil {
			return nil, entities.NewBusinessRuleError("beneficiary_source_invalid",
				"Order has incomplete or conflicting beneficiary positions", nil)
		}
		plan[entry.OrderLineID][entry.BeneficiaryOrdinal-1] = entry
		userIDs[entry.BeneficiaryUserID] = struct{}{}
	}
	for _, allocations := range plan {
		for _, entry := range allocations {
			if entry == nil {
				return nil, entities.NewBusinessRuleError("beneficiary_source_incomplete",
					"not every purchased ticket has a declared recipient", nil)
			}
		}
	}
	ids := make([]uuid.UUID, 0, len(userIDs))
	for id := range userIDs {
		ids = append(ids, id)
	}
	// Stable lock acquisition avoids cross-Order recipient deadlocks when
	// concurrent payment confirmations share the same attendee users.
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	for _, id := range ids {
		user, err := tx.Users().GetByIDForShare(ctx, id)
		if err != nil || user == nil {
			return nil, entities.NewBusinessRuleError("beneficiary_not_eligible",
				"a declared recipient is inactive or no longer verifiable", nil)
		}
		if !user.IsActive || (!user.EmailVerified && !user.PhoneVerified) {
			return nil, entities.NewBusinessRuleError("beneficiary_not_eligible",
				"a declared recipient has not completed identity verification", nil)
		}
	}
	return plan, nil
}
