package entities

import "testing"

func TestEventInventoryUsesSoldAndHeldAcrossTiers(t *testing.T) {
	e := &Event{TicketTiers: []TicketTier{
		{Name: "GA", IsActive: true, Quota: 10, Sold: 3, HeldCount: 2},
		{Name: "VIP", IsActive: false, Quota: 5, Sold: 1, HeldCount: 0},
		{Name: "Reserved", IsActive: true, Quota: 2, Sold: 2, HeldCount: 1},
	}}
	// Current checkout holds reserve the seat, and inactive Tiers no longer
	// expose inventory. Historical fulfilled tickets still count as sold.
	if got := e.GetAvailableTickets(); got != 5 {
		t.Fatalf("available=%d expected5", got)
	}
	if got := e.GetSoldTickets(); got != 6 {
		t.Fatalf("sold=%d expected6", got)
	}
	if got := e.GetTotalCapacity(); got != 12 {
		t.Fatalf("active tier capacity=%d expected12", got)
	}
}
