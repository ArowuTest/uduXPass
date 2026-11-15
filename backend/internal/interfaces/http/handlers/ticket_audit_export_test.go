package handlers

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type syntheticTicketAuditPager struct {
	repositories.TicketRepository
	total    int
	calls    int
	peak     int
	failPage int
}

func ascendingSyntheticTicketID(index int) uuid.UUID {
	var id uuid.UUID
	binary.BigEndian.PutUint64(id[8:], uint64(index))
	return id
}

func (p *syntheticTicketAuditPager) ListEventAuditAfter(
	ctx context.Context, eventID, after uuid.UUID, limit int,
) ([]*entities.Ticket, error) {
	if eventID == uuid.Nil || limit < 1 || limit > ticketAuditExportBatch {
		return nil, errors.New("invalid bounded page")
	}
	p.calls++
	if p.failPage != 0 && p.calls == p.failPage {
		return nil, errors.New("synthetic audit database outage")
	}
	afterIndex := int(binary.BigEndian.Uint64(after[8:]))
	start := afterIndex + 1
	out := make([]*entities.Ticket, 0, limit)
	for n := start; n <= p.total && len(out) < limit; n++ {
		out = append(out, &entities.Ticket{
			ID:           ascendingSyntheticTicketID(n),
			OrderID:      uuid.MustParse("9acd6017-5c7a-41e9-bef7-390205f8911f"),
			OrderLineID:  uuid.MustParse("5e6ef41d-b7f6-40d9-8f2e-9d335f3ca8d2"),
			SerialNumber: fmt.Sprintf("TIX-AUD-%d", n),
			Status:       entities.TicketStatusActive,
			CreatedAt:    time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC),
		})
	}
	if len(out) > p.peak {
		p.peak = len(out)
	}
	return out, nil
}

func TestHistoricalTicketCSVStreamsOver100KWithoutMemoryCap(t *testing.T) {
	pager := &syntheticTicketAuditPager{total: 100017}
	eventID := uuid.New()
	first, err := pager.ListEventAuditAfter(context.Background(), eventID, uuid.Nil, ticketAuditExportBatch)
	if err != nil {
		t.Fatal(err)
	}
	got, err := streamEventTicketAuditCSV(context.Background(), io.Discard, pager, eventID, first)
	if err != nil {
		t.Fatal(err)
	}
	if got != 100017 || pager.peak > ticketAuditExportBatch || pager.calls != 101 {
		t.Fatalf("historical export truncated or unbounded rows=%d peak=%d pages=%d", got, pager.peak, pager.calls)
	}
}

func TestHistoricalTicketCSVProtectsSpreadsheetAndPropagatesReadFailure(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"=IMPORTXML(1,2)", "'=IMPORTXML(1,2)"},
		{" +SUM(1,2)", "' +SUM(1,2)"},
		{"\t@evil", "'\t@evil"},
		{"normal@example.test", "normal@example.test"},
		{"-1", "'-1"},
	} {
		if got := spreadsheetSafeCSVCell(tc.input); got != tc.want {
			t.Fatalf("CSV formula shielding %q=%q expected %q", tc.input, got, tc.want)
		}
	}
	first := []*entities.Ticket{{
		ID:      ascendingSyntheticTicketID(1),
		OrderID: uuid.New(), OrderLineID: uuid.New(),
		SerialNumber: "=cmd|'/C calc'!A0", Status: entities.TicketStatusActive,
		CreatedAt: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC),
	}}
	email := "\t=HYPERLINK(\"http://evil\")"
	tier := "@DANGEROUS"
	first[0].TierName = &tier
	first[0].CustomerEmail = &email
	var buf bytes.Buffer
	count, err := streamEventTicketAuditCSV(context.Background(), &buf,
		&syntheticTicketAuditPager{}, uuid.New(), first)
	if err != nil || count != 1 {
		t.Fatalf("single row export failed: %d %v", count, err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1][1] != "'=cmd|'/C calc'!A0" ||
		!strings.HasPrefix(rows[1][4], "'@") ||
		!strings.HasPrefix(rows[1][5], "'\t=") {
		t.Fatalf("attacker-controlled CSV formula not neutralized: %#v", rows)
	}

	pager := &syntheticTicketAuditPager{total: 1002, failPage: 2}
	first, err = pager.ListEventAuditAfter(context.Background(), uuid.New(), uuid.Nil, ticketAuditExportBatch)
	if err != nil {
		t.Fatal(err)
	}
	count, err = streamEventTicketAuditCSV(context.Background(), io.Discard,
		pager, uuid.New(), first)
	if err == nil || count != 1000 {
		t.Fatalf("repository page failure silently marked CSV complete count=%d err=%v", count, err)
	}
}
