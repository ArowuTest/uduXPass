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

func TestTierAndVenueAvailability(t *testing.T) {
	limit := 6
	event := Event{VenueCapacity: &limit, TicketTiers: []TicketTier{
		{Quota: 8, Sold: 1, HeldCount: 1, IsActive: true},
		{Quota: 8, IsActive: true},
		{Quota: 3, Sold: 2, HeldCount: 1},
	}}
	if got := event.GetAvailableTickets(); got != 1 {
		t.Fatalf("remaining across active tiers = %d, want 1", got)
	}
	tier := event.TicketTiers[0]
	if got := tier.GetAvailableQuantity(); got != 6 {
		t.Fatalf("remaining before venue cap = %d, want 6", got)
	}
	zero := 0
	tier.Available = &zero
	if got := tier.GetAvailableQuantity(); got != 0 {
		t.Fatalf("full venue returned %d", got)
	}
}
