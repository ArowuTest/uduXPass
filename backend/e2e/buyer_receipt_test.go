//go:build e2e

package e2e

import (
	"database/sql"
	"encoding/json"
	"github.com/google/uuid"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPrivateReceipt(t *testing.T) {
	// This test records synthetic manual settlements in the disposable E2E lab.
	for _, endpoint := range []string{base(), auditDatabaseURL()} {
		u, err := url.Parse(endpoint)
		if err != nil || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") || os.Getenv("E2E_SMS_CAPTURE") == "" {
			t.Skip("private receipt fixture requires loopback E2E services and captured SMS")
		}
	}
	admin, buyer := adminLogin(t), buyerToken(t)
	email := "receipt-" + uuid.NewString() + "@example.test"
	pass := uuid.NewString() + "tQ!2"
	st, _ := req(t, "POST", "/v1/auth/register", "", map[string]string{"firstName": "Test", "lastName": "Attendee", "email": email, "password": pass})
	if st != 200 && st != 201 {
		t.Fatalf("synthetic register %d", st)
	}
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var oldDoors sql.NullTime
	var oldCountry sql.NullString
	if err = db.QueryRow("SELECT doors_open,venue_country FROM events WHERE id=$1", demoEventID).Scan(&oldDoors, &oldCountry); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec("UPDATE events SET doors_open=$2,venue_country=$3 WHERE id=$1", demoEventID, oldDoors, oldCountry); err != nil {
			t.Error(err)
		}
	}()
	var doors time.Time
	if err = db.QueryRow("UPDATE events SET doors_open=event_date-interval '2 hours',venue_country='Nigeria' WHERE id=$1 RETURNING doors_open", demoEventID).Scan(&doors); err != nil {
		t.Fatal(err)
	}
	checkSchedule := func(data map[string]any) {
		t.Helper()
		value, _ := data["doors_open"].(string)
		parsed, err := time.Parse(time.RFC3339, value)
		if data["event_date"] == nil || data["event_date"] == "" || data["event_name"] == "" {
			t.Error("missing event identity or start time")
		}
		if err != nil || !parsed.Equal(doors) || data["venue_country"] != "Nigeria" {
			t.Error("missing or incorrect ticket schedule")
		}
	}
	var guest string
	if err = db.QueryRow("UPDATE users SET email_verified=true WHERE email=$1 RETURNING id", email).Scan(&guest); err != nil || guest == "" {
		t.Fatal(err)
	}
	st, b := req(t, "POST", "/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	guestToken, _ := dataMap(b)["access_token"].(string)
	if st != 200 || guestToken == "" {
		t.Fatalf("guest login %d", st)
	}
	for _, personal := range []int{0, 1} {
		people := []map[string]any{{"email": email}}
		if personal == 1 {
			people = append(people, map[string]any{"self": true})
		}
		line := map[string]any{"ticket_tier_id": regularTier, "quantity": len(people), "beneficiaries": people}
		st, b = req(t, "POST", "/v1/orders", buyer, map[string]any{"event_id": demoEventID, "order_lines": []map[string]any{line}}, map[string]string{"Idempotency-Key": uuid.NewString()})
		if st != 201 {
			t.Fatalf("reservation returned %d", st)
		}
		id, _ := dataMap(b)["order_id"].(string)
		amount, _ := dataMap(b)["total_amount"].(float64)
		if id == "" || amount <= 0 {
			t.Fatal("missing receipt details")
		}
		path := "/v1/orders/" + id
		st, b = req(t, "GET", path, buyer, nil)
		pending, _ := dataMap(b)["issuance"].(map[string]any)
		if st != 200 || pending["complete"] != false {
			t.Fatal("unpaid admission shown as issued")
		}
		st, _ = req(t, "POST", "/v1/admin/orders/"+id+"/confirm-payment", admin, map[string]any{"payment_reference": "local-receipt-" + uuid.NewString(), "amount": amount, "reason": "synthetic local receipt fixture"})
		if st != 200 {
			t.Fatalf("synthetic settlement %d", st)
		}
		var guestID, serial string
		if err = db.QueryRow("select id,serial_number from tickets where order_id=$1 and beneficiary_user_id=$2", id, guest).Scan(&guestID, &serial); err != nil {
			t.Fatal(err)
		}
		st, b = req(t, "GET", path, buyer, nil)
		if st != 200 {
			t.Fatalf("receipt status %d", st)
		}
		summary, _ := dataMap(b)["issuance"].(map[string]any)
		checkSchedule(dataMap(b))
		wallet, ok := dataMap(b)["tickets"].([]any)
		if summary["complete"] != true || summary["quantity"] != float64(len(people)) || !ok || len(wallet) != personal {
			t.Fatalf("unexpected counts: %v, %d", summary, len(wallet))
		}
		raw, _ := json.Marshal(b)
		if strings.Contains(string(raw), guestID) || strings.Contains(string(raw), serial) || strings.Contains(string(raw), "qr_code_data") {
			t.Fatal("guest admission details in receipt")
		}
		st, b = req(t, "GET", path+"/tickets", buyer, nil)
		raw, _ = json.Marshal(b)
		if st != 200 || dataMap(b)["total"] != float64(personal) || strings.Contains(string(raw), guestID) || strings.Contains(string(raw), serial) {
			t.Fatal("wrong buyer wallet")
		}
		if st, _ := req(t, "GET", path, guestToken, nil); st != 403 {
			t.Fatal("recipient can see financial order")
		}
		ticketPath := "/v1/user/tickets/" + guestID
		if st, _ := req(t, "GET", ticketPath, buyer, nil); st != 403 {
			t.Fatal("payer can retrieve guest ticket")
		}
		st, b = req(t, "GET", ticketPath, guestToken, nil)
		checkSchedule(dataMap(b))
		qr, _ := dataMap(b)["qr_code_data"].(string)
		if st != 200 || qr == "" || dataMap(b)["serial_number"] != serial {
			t.Fatal("guest could not open personal ticket")
		}
		t.Logf("PASS local settlement: %d issued, %d personal, private attendee QR and buyer receipt verified", len(people), personal)
	}
}
