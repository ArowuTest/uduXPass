package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type seatRepository struct {
	db DB
}

// NewSeatRepository creates a seat repository over a *sqlx.DB.
func NewSeatRepository(db *sqlx.DB) repositories.SeatRepository {
	return &seatRepository{db: db}
}

// NewSeatRepositoryWithTx creates a seat repository over a transaction.
func NewSeatRepositoryWithTx(tx *sqlx.Tx) repositories.SeatRepository {
	return &seatRepository{db: tx}
}

// seatInsertChunk bounds rows per INSERT. Each seat binds 12 params and Postgres caps
// a statement at 65535 params (~5461 seats), so we chunk well under that. Without this,
// a tier with more than ~5.4k seats would fail to insert outright.
const seatInsertChunk = 2000

// CreateBatch inserts a generated seat pool, chunked to stay under the param limit.
func (r *seatRepository) CreateBatch(ctx context.Context, seats []*entities.Seat) error {
	if len(seats) == 0 {
		return nil
	}
	const query = `
		INSERT INTO seats (
			id, event_id, ticket_tier_id, section_label, row_label, seat_number,
			label, status, order_id, ticket_id, created_at, updated_at
		) VALUES (
			:id, :event_id, :ticket_tier_id, :section_label, :row_label, :seat_number,
			:label, :status, :order_id, :ticket_id, :created_at, :updated_at
		)`
	for start := 0; start < len(seats); start += seatInsertChunk {
		end := start + seatInsertChunk
		if end > len(seats) {
			end = len(seats)
		}
		if _, err := r.db.NamedExecContext(ctx, query, seats[start:end]); err != nil {
			return fmt.Errorf("failed to create seats batch [%d:%d]: %w", start, end, err)
		}
	}
	return nil
}

// AllocateSeats atomically claims `quantity` available seats for a tier. The CTE locks
// the chosen rows with FOR UPDATE SKIP LOCKED so two concurrent allocations can never
// pick the same seat, then the outer UPDATE marks them sold and returns them.
func (r *seatRepository) AllocateSeats(ctx context.Context, tierID, orderID uuid.UUID, quantity int) ([]*entities.Seat, error) {
	if quantity <= 0 {
		return nil, nil
	}
	query := `
		WITH picked AS (
			SELECT id
			FROM   seats
			WHERE  ticket_tier_id = $1 AND status = 'available'
			ORDER  BY row_label, seat_number, label
			LIMIT  $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE seats
		SET    status = 'sold', order_id = $3, updated_at = NOW()
		WHERE  id IN (SELECT id FROM picked)
		RETURNING id, event_id, ticket_tier_id, section_label, row_label, seat_number,
		          label, status, order_id, ticket_id, created_at, updated_at`

	var seats []*entities.Seat
	if err := r.db.SelectContext(ctx, &seats, query, tierID, quantity, orderID); err != nil {
		return nil, fmt.Errorf("failed to allocate seats for tier %s: %w", tierID, err)
	}
	if len(seats) < quantity {
		// Should not happen: the count-based capacity hold already guaranteed enough
		// seats. Returning an error rolls back the whole payment tx (fail safe — never
		// issue a seatless ticket for an assigned tier).
		return nil, fmt.Errorf("%w: only %d of %d seats available for tier %s",
			entities.ErrInsufficientTickets, len(seats), quantity, tierID)
	}
	return seats, nil
}

// ReleaseByOrder returns an order's seats to the available pool.
func (r *seatRepository) ReleaseByOrder(ctx context.Context, orderID uuid.UUID) error {
	query := `
		UPDATE seats
		SET    status = 'available', order_id = NULL, ticket_id = NULL, updated_at = NOW()
		WHERE  order_id = $1`
	if _, err := r.db.ExecContext(ctx, query, orderID); err != nil {
		return fmt.Errorf("failed to release seats for order %s: %w", orderID, err)
	}
	return nil
}

// CountByTier returns total + available seat counts for a tier.
func (r *seatRepository) CountByTier(ctx context.Context, tierID uuid.UUID) (int, int, error) {
	var row struct {
		Total     int `db:"total"`
		Available int `db:"available"`
	}
	query := `
		SELECT COUNT(*) AS total,
		       COUNT(*) FILTER (WHERE status = 'available') AS available
		FROM   seats
		WHERE  ticket_tier_id = $1`
	if err := r.db.GetContext(ctx, &row, query, tierID); err != nil {
		return 0, 0, fmt.Errorf("failed to count seats for tier %s: %w", tierID, err)
	}
	return row.Total, row.Available, nil
}

// ReleaseByIDsForOrder releases only the seats associated with Tickets that
// were ACTIVE before refund voiding. The caller locks those Ticket rows in its
// UoW, preventing concurrent Scanner redemption from changing the returned
// physical-seat inventory. Redeemed tickets are intentionally excluded.
func (r *seatRepository) ReleaseByIDsForOrder(
	ctx context.Context, orderID uuid.UUID, seatIDs []uuid.UUID,
) error {
	if len(seatIDs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(seatIDs))
	seen := make(map[uuid.UUID]struct{}, len(seatIDs))
	for _, id := range seatIDs {
		if id == uuid.Nil {
			return entities.ErrInvalidInput
		}
		if _, already := seen[id]; already {
			return entities.ErrInvalidInput
		}
		seen[id] = struct{}{}
		ids = append(ids, id.String())
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE seats
		   SET status='available', order_id=NULL, ticket_id=NULL,
		       updated_at=clock_timestamp()
		 WHERE id = ANY($2::uuid[])
		   AND order_id=$1 AND status='sold'
	`, orderID, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("release only unredeemed assigned seats: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read assigned seat release result: %w", err)
	}
	if affected != int64(len(ids)) {
		return fmt.Errorf("assigned seat custody drift: released %d of %d unredeemed seats", affected, len(ids))
	}
	return nil
}
