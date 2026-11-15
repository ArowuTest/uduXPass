package handlers

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

// ticketAuditExportBatch is a technical memory/network-page bound, not a
// business limit. This export covers arbitrarily many issued Tickets.
const ticketAuditExportBatch = 1000

var ticketAuditHeaders = []string{
	"ticket_id", "serial_number", "order_id", "order_line_id",
	"tier_name", "customer_email", "status", "redeemed_at", "created_at",
}

// spreadsheetSafeCSVCell prevents spreadsheet formula interpretation of
// attacker-controlled names/emails when Finance opens a CSV in Excel/Sheets.
// csv.Writer still performs RFC4180 quoting and escaping separately.
func spreadsheetSafeCSVCell(value string) string {
	trimmed := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\uFEFF'
	})
	if trimmed == "" {
		return value
	}
	switch trimmed[0] {
	case '=', '+', '-', '@':
		return "'" + value
	}
	return value
}

func ticketAuditRow(ticket *entities.Ticket) ([]string, error) {
	if ticket == nil || ticket.ID == uuid.Nil || ticket.OrderID == uuid.Nil ||
		ticket.OrderLineID == uuid.Nil {
		return nil, fmt.Errorf("incomplete historical ticket audit identity")
	}
	redeemed := ""
	if ticket.RedeemedAt != nil {
		redeemed = ticket.RedeemedAt.UTC().Format(time.RFC3339)
	}
	return []string{
		ticket.ID.String(), spreadsheetSafeCSVCell(ticket.SerialNumber),
		ticket.OrderID.String(), ticket.OrderLineID.String(),
		spreadsheetSafeCSVCell(derefStr(ticket.TierName)),
		spreadsheetSafeCSVCell(derefStr(ticket.CustomerEmail)),
		string(ticket.Status), redeemed, ticket.CreatedAt.UTC().Format(time.RFC3339),
	}, nil
}

// streamEventTicketAuditCSV writes the already-prefetched first page and
// continues with exclusive UUID keysets. The handler can return HTTP500 when
// that first repository query fails, before any CSV bytes are committed.
// Later stream failures are signaled through an HTTP response trailer.
func streamEventTicketAuditCSV(
	ctx context.Context,
	out io.Writer,
	repo repositories.TicketRepository,
	eventID uuid.UUID,
	first []*entities.Ticket,
) (int, error) {
	if ctx == nil || out == nil || repo == nil || eventID == uuid.Nil {
		return 0, fmt.Errorf("ticket CSV export requires a valid context, writer and repository")
	}
	writer := csv.NewWriter(out)
	if err := writer.Write(ticketAuditHeaders); err != nil {
		return 0, err
	}
	pages := first
	afterID := uuid.Nil
	total := 0
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		for _, ticket := range pages {
			if ticket == nil || ticket.ID == uuid.Nil ||
				(afterID != uuid.Nil && ticket.ID.String() <= afterID.String()) {
				return total, fmt.Errorf("ticket audit cursor did not advance")
			}
			row, err := ticketAuditRow(ticket)
			if err != nil {
				return total, err
			}
			if err := writer.Write(row); err != nil {
				return total, err
			}
			afterID = ticket.ID
			total++
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			return total, err
		}
		if len(pages) < ticketAuditExportBatch {
			return total, nil
		}
		next, err := repo.ListEventAuditAfter(ctx, eventID, afterID, ticketAuditExportBatch)
		if err != nil {
			return total, fmt.Errorf("continue historical ticket CSV after %d rows: %w", total, err)
		}
		pages = next
	}
}
