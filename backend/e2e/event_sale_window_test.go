//go:build e2e

package e2e

import (
	"database/sql"
	"testing"

	"github.com/google/uuid"
)

// Each run owns its fixtures. Never change the shared buyer or scanner event.
func TestEventVisibilityAndReservationWindow(t *testing.T) {
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	buyer := buyerToken(t)
	for _, tc := range []struct {
		name, status                       string
		startHours, endHours, publicStatus int
	}{
		{"draft", "draft", -2, 2, 404},
		{"early", "published", 1, 2, 200},
		{"closed", "published", -2, -1, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event, tier := uuid.NewString(), uuid.NewString()
			slug := "sale-window-" + event
			var inserted string
			err := db.QueryRow(`
              INSERT INTO events(id, organizer_id, name, slug, event_date, venue_name, venue_address, venue_city, venue_country, venue_capacity, status, is_active, sale_start, sale_end)
              SELECT $1, organizer_id, 'Sale window test', $2, now()+interval '8 days', 'Test venue', 'Test address', 'Lagos', 'Nigeria', 2, $3, true,
                now()+$4::int*interval '1 hour', now()+$5::int*interval '1 hour'
              FROM events WHERE id=$6 RETURNING id`, event, slug, tc.status, tc.startHours, tc.endHours, demoEventID).Scan(&inserted)
			if err != nil || inserted != event {
				t.Fatalf("create event fixture: %v", err)
			}
			defer func() {
				if _, e := db.Exec("DELETE FROM events WHERE id=$1", event); e != nil {
					t.Error(e)
				}
			}()
			if _, err = db.Exec(`INSERT INTO ticket_tiers(id,event_id,name,price,quota,is_active,is_on_sale,sold,held_count)
              VALUES($1,$2,'Standard',1000,2,true,true,0,0)`, tier, event); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if _, e := db.Exec("DELETE FROM ticket_tiers WHERE id=$1", tier); e != nil {
					t.Error(e)
				}
			}()
			for _, key := range []string{event, slug} {
				for _, suffix := range []string{"", "/tiers"} {
					status, body := req(t, "GET", "/v1/events/"+key+suffix, "", nil)
					if status != tc.publicStatus {
						t.Fatalf("%s%s status %d", key, suffix, status)
					}
					if status == 404 && body["data"] != nil {
						t.Fatal("unpublished data returned")
					}
					if status == 200 && suffix == "" && dataMap(body)["is_on_sale"] != false {
						t.Fatal("event marked purchasable")
					}
					if status == 200 && suffix == "/tiers" {
						rows, ok := body["data"].([]any)
						if !ok || len(rows) != 1 {
							t.Fatal("expected one visible tier")
						}
						row, ok := rows[0].(map[string]any)
						if !ok || row["is_on_sale"] != false {
							t.Fatal("tier marked purchasable")
						}
					}
				}
			}
			line := map[string]any{"ticket_tier_id": tier, "quantity": 1, "beneficiaries": []map[string]any{{"self": true}}}
			status, _ := req(t, "POST", "/v1/orders", buyer, map[string]any{"order_lines": []map[string]any{line}}, map[string]string{"Idempotency-Key": uuid.NewString()})
			if status != 422 {
				t.Fatalf("reservation returned %d, want 422", status)
			}
			var held, sold, committed int
			err = db.QueryRow(`SELECT tt.held_count,tt.sold,vc.committed FROM ticket_tiers tt
                JOIN uduxpass_event_capacity_authority vc ON vc.event_id=tt.event_id WHERE tt.id=$1`, tier).Scan(&held, &sold, &committed)
			if err != nil || held != 0 || sold != 0 || committed != 0 {
				t.Fatalf("inventory after rejection: %d held, %d sold, %d committed, %v", held, sold, committed, err)
			}
		})
	}
}
