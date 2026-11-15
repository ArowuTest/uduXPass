package events

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// assignedSeatPlan is a bounded-memory creation plan, not a second Seat model.
// Ticket-tier quota is the exact validated physical row count, and only the
// existing UoW-bound SeatRepository writes rows to authoritative PostgreSQL.
type assignedSeatPlan struct {
	section     string
	prefix      string
	flatCount   int
	rows        []string
	rowCount    int
	seatsPerRow int
	total       int
}

// The PostgreSQL seat_number / tier quota columns use INTEGER. This bound
// follows the database representation, NOT an arbitrary product/business cap.
const maximumPhysicalSeats = math.MaxInt32

// seatGenerationBatchSize bounds heap use and statement size. This is an
// implementation batch width, not an Event ticket policy.
const seatGenerationBatchSize = 1000

func planAssignedSeats(tierName string, layout *SeatLayoutRequest) (*assignedSeatPlan, error) {
	if layout == nil {
		return nil, fmt.Errorf("assigned seating requires an explicit seat layout")
	}
	section := strings.TrimSpace(layout.SectionLabel)
	if section == "" {
		section = strings.TrimSpace(tierName)
	}
	if section == "" || !utf8.ValidString(section) || utf8.RuneCountInString(section) > 60 {
		return nil, fmt.Errorf("seat section must be 1–60 valid Unicode characters")
	}
	p := &assignedSeatPlan{section: section, prefix: seatLabelPrefix(section)}
	if layout.FlatCount < 0 || layout.RowCount < 0 || layout.SeatsPerRow < 0 {
		return nil, fmt.Errorf("seat counts must not be negative")
	}
	if layout.FlatCount > 0 {
		if layout.RowCount != 0 || layout.SeatsPerRow != 0 || len(layout.Rows) != 0 {
			return nil, fmt.Errorf("flat_count and rowed seat layout are mutually exclusive")
		}
		if layout.FlatCount > maximumPhysicalSeats {
			return nil, fmt.Errorf("seat count exceeds PostgreSQL INTEGER representation")
		}
		p.flatCount = layout.FlatCount
		p.total = layout.FlatCount
		return p, nil
	}

	if layout.SeatsPerRow <= 0 || layout.SeatsPerRow > maximumPhysicalSeats {
		return nil, fmt.Errorf("seats_per_row must be a positive PostgreSQL integer")
	}
	if layout.RowCount > 0 && len(layout.Rows) > 0 {
		return nil, fmt.Errorf("choose explicit row labels or row_count, not both")
	}
	if layout.RowCount == 0 && len(layout.Rows) == 0 {
		return nil, fmt.Errorf("rowed seating requires rows or row_count")
	}
	p.seatsPerRow = layout.SeatsPerRow
	p.rowCount = layout.RowCount
	if len(layout.Rows) > 0 {
		p.rows = make([]string, 0, len(layout.Rows))
		seen := make(map[string]struct{}, len(layout.Rows))
		for _, value := range layout.Rows {
			row := strings.ToUpper(strings.TrimSpace(value))
			if row == "" || !utf8.ValidString(row) || utf8.RuneCountInString(row) > 20 {
				return nil, fmt.Errorf("row labels must be 1–20 valid Unicode characters")
			}
			if _, exists := seen[row]; exists {
				return nil, fmt.Errorf("duplicate row label %q", row)
			}
			seen[row] = struct{}{}
			p.rows = append(p.rows, row)
		}
		p.rowCount = len(p.rows)
	}
	if p.rowCount <= 0 || p.rowCount > maximumPhysicalSeats/layout.SeatsPerRow {
		return nil, fmt.Errorf("rowed seating exceeds the PostgreSQL seat capacity representation")
	}
	p.total = p.rowCount * p.seatsPerRow

	// A seat label is unique within an Event and stored in VARCHAR(60).
	// Reject layouts that would overflow its byte/character-safe rendering
	// before opening a transaction or writing any Event/Tier rows.
	for i := 0; i < p.rowCount; i++ {
		row := p.rowAt(i)
		label := fmt.Sprintf("%s-%s-%d", p.prefix, row, p.seatsPerRow)
		if utf8.RuneCountInString(label) > 60 {
			return nil, fmt.Errorf("seat label %q exceeds PostgreSQL VARCHAR(60)", label)
		}
		if len(p.rows) == 0 {
			// Auto-generated Excel row labels grow monotonically, so checking
			// the last generated row is sufficient for all previous rows.
			break
		}
	}
	if len(p.rows) == 0 {
		last := fmt.Sprintf("%s-%s-%d", p.prefix, p.rowAt(p.rowCount-1), p.seatsPerRow)
		if utf8.RuneCountInString(last) > 60 {
			return nil, fmt.Errorf("last seat label exceeds PostgreSQL VARCHAR(60)")
		}
	}
	return p, nil
}

func (p *assignedSeatPlan) rowAt(index int) string {
	if len(p.rows) != 0 {
		return p.rows[index]
	}
	return excelColLabel(index)
}

func (p *assignedSeatPlan) eachBatch(
	ctx context.Context, eventID, tierID uuid.UUID,
	commit func([]*entities.Seat) error,
) error {
	if p == nil || commit == nil || eventID == uuid.Nil || tierID == uuid.Nil {
		return fmt.Errorf("valid assigned seat plan, identities and sink are required")
	}
	size := seatGenerationBatchSize
	if p.total < size {
		size = p.total
	}
	buffer := make([]*entities.Seat, 0, size)
	now := time.Now().UTC()
	generated := 0
	emit := func(row string, number int, label string) error {
		buffer = append(buffer, &entities.Seat{
			ID: uuid.New(), EventID: eventID, TicketTierID: tierID,
			SectionLabel: p.section, RowLabel: row, SeatNumber: number,
			Label: label, Status: entities.SeatStatusAvailable,
			CreatedAt: now, UpdatedAt: now,
		})
		generated++
		if len(buffer) == cap(buffer) {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := commit(buffer); err != nil {
				return err
			}
			buffer = buffer[:0]
		}
		return nil
	}
	if p.flatCount > 0 {
		for i := 1; i <= p.flatCount; i++ {
			if err := emit("", i, p.prefix+"-"+strconv.Itoa(i)); err != nil {
				return err
			}
		}
	} else {
		for rowIndex := 0; rowIndex < p.rowCount; rowIndex++ {
			row := p.rowAt(rowIndex)
			for i := 1; i <= p.seatsPerRow; i++ {
				if err := emit(row, i, fmt.Sprintf("%s-%s-%d", p.prefix, row, i)); err != nil {
					return err
				}
			}
		}
	}
	if len(buffer) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := commit(buffer); err != nil {
			return err
		}
	}
	if generated != p.total {
		return fmt.Errorf("physical seat generation mismatch: generated %d, expected %d", generated, p.total)
	}
	return nil
}
