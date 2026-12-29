//go:build e2e

// Package e2e is a full-stack end-to-end suite that runs against a live backend
// (HTTP), proving the critical journeys including admin-managed config:
//   - admin login + change a config setting + assert it takes effect
//   - phone (MSISDN) + OTP signup end-to-end (OTP read from a private test-only SMS capture file)
//   - buyer order with the admin-configured booking fee applied
//   - admin manual payment confirmation -> tickets generated
//   - complimentary (free) ticket allocation -> recipient sees it on their dashboard
//   - scanner login
//
// Run:  go test -tags e2e ./e2e/...
// Env:  E2E_BASE (default http://localhost:8080), E2E_SMS_CAPTURE (private test SMS capture path).
//
// Requires the backend started with SEED_DEMO_DATA=true (admin/scanner) and
// UDUXPASS_E2E_SEED=YES (demo event + tiers).
package e2e

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	adminEmail   = "tunde@uduxpass.com"
	adminPass    = "Admin@123"
	scannerUser  = "bisi"
	scannerPass  = "Scanner@123"
	demoEventID  = "22222222-2222-2222-2222-222222222222"
	regularTier  = "33333333-3333-3333-3333-333333333333"
	regularPrice = 30000.0
)

func base() string {
	if v := os.Getenv("E2E_BASE"); v != "" {
		return v
	}
	return "http://localhost:8080"
}

// req is a tiny JSON HTTP helper. Returns status + decoded body map.
func req(t *testing.T, method, path, token string, body any, headers ...map[string]string) (int, map[string]any) {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	r, err := http.NewRequest(method, base()+path, rdr)
	if err != nil {
		t.Fatalf("build request %s %s: %v", method, path, err)
	}
	r.Header.Set("Content-Type", "application/json")
	for _, h := range headers {
		for k, v := range h {
			r.Header.Set(k, v)
		}
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// dataMap returns body["data"] as a map.
func dataMap(m map[string]any) map[string]any {
	if d, ok := m["data"].(map[string]any); ok {
		return d
	}
	return map[string]any{}
}

type capturedSMS struct {
	Phone   string `json:"phone"`
	Message string `json:"message"`
}

// otpFromCapture extracts the newest OTP for a normalized phone from the
// permission-restricted E2E SMS sink. Production code never exposes or logs it.
func otpFromCapture(t *testing.T, normPhone string) string {
	t.Helper()
	capturePath := os.Getenv("E2E_SMS_CAPTURE")
	if capturePath == "" {
		t.Skip("E2E_SMS_CAPTURE not set — cannot read the test SMS sink")
	}
	codePattern := regexp.MustCompile(`verification code is (\d{4,8})`)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(capturePath)
		if err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			for i := len(lines) - 1; i >= 0; i-- {
				var record capturedSMS
				if json.Unmarshal([]byte(lines[i]), &record) != nil || record.Phone != normPhone {
					continue
				}
				match := codePattern.FindStringSubmatch(record.Message)
				if len(match) == 2 {
					return match[1]
				}
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("OTP for %s not found in capture file %s", normPhone, capturePath)
	return ""
}

func TestHealth(t *testing.T) {
	st, _ := req(t, "GET", "/health", "", nil)
	if st != 200 {
		t.Fatalf("/health = %d, want 200", st)
	}
}

// resolveAdmin handles the must_change_password gate once: a freshly-seeded admin
// is created with must_change_password=true, so admin operations are blocked until
// the password is changed. This logs in, and if the gate is active, changes the
// password to a known value and re-logs-in. The working password is cached.
var (
	adminOnce sync.Once
	adminPwd  = adminPass // resolved working password
)

func tryAdminLogin(pwd string) (int, string) {
	st, b := func() (int, map[string]any) {
		var out map[string]any
		body, _ := json.Marshal(map[string]string{"email": adminEmail, "password": pwd})
		r, _ := http.NewRequest("POST", base()+"/v1/admin/auth/login", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			return 0, nil
		}
		defer resp.Body.Close()
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}()
	if st != 200 {
		return st, ""
	}
	tok, _ := dataMap(b)["access_token"].(string)
	return st, tok
}

func adminLogin(t *testing.T) string {
	adminOnce.Do(func() {
		// 1. Try the seed password.
		st, tok := tryAdminLogin(adminPass)
		if st == 200 && tok != "" {
			// Probe a gated endpoint to detect must_change_password.
			gst, _ := req(t, "GET", "/v1/admin/settings", tok, nil)
			if gst == 200 {
				adminPwd = adminPass
				return
			}
			// Gate active — change password, then it becomes the working password.
			const newPwd = "E2eAdmin!2345"
			cst, _ := req(t, "POST", "/v1/admin/auth/change-password", tok, map[string]string{
				"current_password": adminPass, "new_password": newPwd, "confirm_password": newPwd,
			})
			if cst == 200 {
				adminPwd = newPwd
				return
			}
		}
		// 2. Seed password failed (re-run on a DB where it was already changed).
		if _, tok := tryAdminLogin("E2eAdmin!2345"); tok != "" {
			adminPwd = "E2eAdmin!2345"
		}
	})

	_, tok := tryAdminLogin(adminPwd)
	if tok == "" {
		t.Fatalf("admin login failed with resolved password")
	}
	return tok
}

// restoreSettings snapshots only the effective values the test will change.
// Register before the first write so failed assertions cannot leave a gate active.
func restoreSettings(t *testing.T, admin string, keys ...string) {
	t.Helper()
	st, body := req(t, "GET", "/v1/admin/settings", admin, nil)
	if st != 200 {
		t.Fatalf("snapshot settings = %d", st)
	}
	values, _ := dataMap(body)["values"].(map[string]any)
	original := make(map[string]string, len(keys))
	for _, key := range keys {
		value, ok := values[key].(string)
		if !ok {
			t.Fatalf("missing setting %s", key)
		}
		original[key] = value
	}
	t.Cleanup(func() {
		st, body := req(t, "PUT", "/v1/admin/settings", admin, original)
		if st != 200 {
			t.Errorf("restore settings %v = %d", keys, st)
			return
		}
		restored, _ := dataMap(body)["values"].(map[string]any)
		for key, want := range original {
			if restored[key] != want {
				t.Errorf("setting %s was not restored", key)
			}
		}
	})
}

// TestConfigTakesEffect proves admin-managed config: change booking fee, read it back.
func TestConfigTakesEffect(t *testing.T) {
	tok := adminLogin(t)
	restoreSettings(t, tok, "booking_fee_percentage")

	// Change it.
	st, _ := req(t, "PUT", "/v1/admin/settings", tok, map[string]string{"booking_fee_percentage": "4.0"})
	if st != 200 {
		t.Fatalf("PUT settings = %d", st)
	}
	// Read back.
	_, b2 := req(t, "GET", "/v1/admin/settings", tok, nil)
	v2, _ := dataMap(b2)["values"].(map[string]any)
	if got, _ := v2["booking_fee_percentage"].(string); got != "4.0" {
		t.Fatalf("booking_fee after change = %q, want 4.0", got)
	}

	// Validation: out-of-bounds rejected.
	st, _ = req(t, "PUT", "/v1/admin/settings", tok, map[string]string{"booking_fee_percentage": "500"})
	if st != 400 {
		t.Fatalf("PUT invalid booking fee = %d, want 400", st)
	}
}

// TestEmailSignupAndLogin proves email auth.
func TestEmailSignupAndLogin(t *testing.T) {
	email := fmt.Sprintf("buyer-%d@e2e.test", time.Now().UnixNano())
	st, b := req(t, "POST", "/v1/auth/register", "", map[string]string{
		"firstName": "E2E", "lastName": "Buyer", "email": email, "password": "E2eTest!2345",
	})
	if st != 200 && st != 201 {
		t.Fatalf("register = %d (%v)", st, b)
	}
	st, b = req(t, "POST", "/v1/auth/login", "", map[string]string{"email": email, "password": "E2eTest!2345"})
	if st != 200 {
		t.Fatalf("login = %d (%v)", st, b)
	}
	if tok, _ := dataMap(b)["access_token"].(string); tok == "" {
		t.Fatalf("login: no token (%v)", b)
	}
}

// TestRefreshTokenReplayRevokesFamily proves one-time rotation and family-wide revocation.
func TestRefreshTokenReplayRevokesFamily(t *testing.T) {
	email := fmt.Sprintf("refresh-%d@e2e.test", time.Now().UnixNano())
	st, body := req(t, "POST", "/v1/auth/register", "", map[string]string{"firstName": "Refresh", "lastName": "Replay", "email": email, "password": "E2eTest!2345"})
	if st != http.StatusCreated {
		t.Fatalf("register = %d (%v)", st, body)
	}
	oldToken, _ := body["refresh_token"].(string)
	if oldToken == "" {
		t.Fatalf("register returned no refresh token: %v", body)
	}
	st, first := req(t, "POST", "/v1/auth/refresh", "", map[string]string{"refresh_token": oldToken})
	if st != http.StatusOK {
		t.Fatalf("first refresh = %d (%v)", st, first)
	}
	newToken, _ := dataMap(first)["refresh_token"].(string)
	if newToken == "" {
		t.Fatalf("first refresh returned no token: %v", first)
	}
	st, _ = req(t, "POST", "/v1/auth/refresh", "", map[string]string{"refresh_token": oldToken})
	if st != http.StatusUnauthorized {
		t.Fatalf("replayed refresh = %d, want 401", st)
	}
	st, _ = req(t, "POST", "/v1/auth/refresh", "", map[string]string{"refresh_token": newToken})
	if st != http.StatusUnauthorized {
		t.Fatalf("replacement after replay = %d, want 401", st)
	}
}

// TestPhoneOTPSignup proves phone identity end-to-end through the test SMS adapter.
func TestPhoneOTPSignup(t *testing.T) {
	raw := fmt.Sprintf("080%08d", time.Now().UnixNano()%100000000)
	norm := "234" + raw[1:]
	st, _ := req(t, "POST", "/v1/auth/phone/initiate", "", map[string]string{"phone": raw})
	if st != 200 {
		t.Fatalf("phone initiate = %d", st)
	}
	code := otpFromCapture(t, norm)
	st, b := req(t, "POST", "/v1/auth/phone/verify", "", map[string]string{"phone": raw, "otp": code})
	if st != 200 {
		t.Fatalf("phone verify = %d (%v)", st, b)
	}
	d := dataMap(b)
	if tok, _ := d["access_token"].(string); tok == "" {
		t.Fatalf("phone verify: no token (%v)", b)
	}
	user, _ := d["user"].(map[string]any)
	if ap, _ := user["auth_provider"].(string); ap != "phone" {
		t.Fatalf("auth_provider = %q, want phone", ap)
	}
}

// buyerToken obtains a verified buyer through the same OTP flow as customers.
func buyerToken(t *testing.T) string {
	t.Helper()
	raw := fmt.Sprintf("080%08d", time.Now().UnixNano()%100000000)
	st, b := req(t, "POST", "/v1/auth/phone/initiate", "", map[string]string{"phone": raw})
	if st != 200 {
		t.Fatalf("buyer OTP initiation = %d", st)
	}
	code := otpFromCapture(t, "234"+raw[1:])
	st, b = req(t, "POST", "/v1/auth/phone/verify", "", map[string]string{"phone": raw, "otp": code})
	tok, _ := dataMap(b)["access_token"].(string)
	if st != 200 || tok == "" {
		t.Fatalf("verified buyer login = %d", st)
	}
	return tok
}

func TestUnverifiedBuyerCannotReserve(t *testing.T) {
	email := fmt.Sprintf("unverified-%d@e2e.test", time.Now().UnixNano())
	st, _ := req(t, "POST", "/v1/auth/register", "", map[string]string{"firstName": "Unverified", "lastName": "Buyer", "email": email, "password": "E2eTest!2345"})
	if st != 200 && st != 201 {
		t.Fatalf("register unverified buyer = %d", st)
	}
	st, b := req(t, "POST", "/v1/auth/login", "", map[string]string{"email": email, "password": "E2eTest!2345"})
	tok, _ := dataMap(b)["access_token"].(string)
	if st != 200 || tok == "" {
		t.Fatalf("login unverified buyer = %d", st)
	}
	st, b = req(t, "POST", "/v1/orders", tok, map[string]any{
		"event_id":    demoEventID,
		"order_lines": []map[string]any{{"ticket_tier_id": regularTier, "quantity": 1, "beneficiaries": []map[string]any{{"self": true}}}},
	})
	raw, _ := json.Marshal(b)
	if st != 400 || !strings.Contains(string(raw), "recipient identity is not verified") {
		t.Fatalf("unverified reservation = %d (%v)", st, b)
	}
}

// TestOrderAppliesBookingFee proves the admin-configured booking fee flows into orders.
func TestOrderAppliesBookingFee(t *testing.T) {
	admin := adminLogin(t)
	restoreSettings(t, admin, "booking_fee_percentage")
	// Set a known fee.
	if st, _ := req(t, "PUT", "/v1/admin/settings", admin, map[string]string{"booking_fee_percentage": "2.5"}); st != 200 {
		t.Fatalf("set booking fee = %d", st)
	}

	buyer := buyerToken(t)
	st, b := req(t, "POST", "/v1/orders", buyer, map[string]any{
		"event_id":    demoEventID,
		"order_lines": []map[string]any{{"ticket_tier_id": regularTier, "quantity": 1, "beneficiaries": []map[string]any{{"self": true}}}},
	})
	if st != 200 && st != 201 {
		t.Fatalf("create order = %d (%v)", st, b)
	}
	d := dataMap(b)
	total, _ := d["total_amount"].(float64)
	order, _ := d["order"].(map[string]any)
	var fee float64
	if order != nil {
		fee, _ = order["booking_fee"].(float64)
	}
	wantFee := regularPrice * 0.025
	if fee < wantFee-1 || fee > wantFee+1 {
		t.Fatalf("booking_fee = %.2f, want ~%.2f", fee, wantFee)
	}
	if total < regularPrice+wantFee-1 {
		t.Fatalf("total = %.2f, want ~%.2f", total, regularPrice+wantFee)
	}

	// Invalid optional cancellation JSON must never release inventory.
	orderID, _ := order["id"].(string)
	if orderID == "" {
		t.Fatal("order ID missing")
	}
	if st, _ := req(t, "POST", "/v1/admin/orders/"+orderID+"/cancel", admin, map[string]any{"unexpected": true}); st != 400 {
		t.Fatalf("malformed cancellation = %d", st)
	}
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var state string
	if err = db.QueryRow("SELECT status FROM orders WHERE id=$1", orderID).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("invalid cancellation changed order: %s %v", state, err)
	}
	if st, _ := req(t, "POST", "/v1/admin/orders/"+orderID+"/cancel", admin, nil); st != 200 {
		t.Fatalf("valid empty cancellation = %d", st)
	}
}

// TestCompAllocation proves free-ticket allocation: admin allocates to an MSISDN,
// the recipient logs in with phone OTP and sees the ticket on their dashboard.
func TestCompAllocation(t *testing.T) {
	admin := adminLogin(t)
	raw := fmt.Sprintf("081%08d", time.Now().UnixNano()%100000000)
	norm := "234" + raw[1:]

	st, b := req(t, "POST", "/v1/admin/events/"+demoEventID+"/comp-tickets", admin, map[string]any{
		"ticket_tier_id": regularTier,
		"phone_numbers":  []string{raw},
		"note":           "e2e comp",
	})
	if st != 200 {
		t.Fatalf("comp allocate = %d (%v)", st, b)
	}
	if issued, _ := dataMap(b)["issued"].(float64); issued != 1 {
		t.Fatalf("comp issued = %v, want 1 (%v)", dataMap(b)["issued"], b)
	}

	// Recipient logs in via phone OTP.
	req(t, "POST", "/v1/auth/phone/initiate", "", map[string]string{"phone": raw})
	code := otpFromCapture(t, norm)
	_, vb := req(t, "POST", "/v1/auth/phone/verify", "", map[string]string{"phone": raw, "otp": code})
	tok, _ := dataMap(vb)["access_token"].(string)
	if tok == "" {
		t.Fatalf("recipient phone login failed (%v)", vb)
	}

	// Ticket should be on their dashboard.
	st, tb := req(t, "GET", "/v1/user/tickets", tok, nil)
	if st != 200 {
		t.Fatalf("GET user tickets = %d (%v)", st, tb)
	}
	d := dataMap(tb)
	total, _ := d["total"].(float64)
	if total < 1 {
		t.Fatalf("recipient has %v tickets, want >=1 (%v)", d["total"], tb)
	}
}

// TestScannerLogin proves scanner auth (audience-separated token).
func TestScannerLogin(t *testing.T) {
	st, b := req(t, "POST", "/v1/scanner/auth/login", "", map[string]string{"username": scannerUser, "password": scannerPass})
	if st != 200 {
		t.Fatalf("scanner login = %d (%v)", st, b)
	}
	d := dataMap(b)
	tok, _ := d["access_token"].(string)
	if tok == "" {
		// some responses nest under data, others flat — accept either
		if t2, ok := b["access_token"].(string); ok {
			tok = t2
		}
	}
	if tok == "" {
		t.Fatalf("scanner login: no token (%v)", b)
	}
	// Authenticated scanner endpoint should work with the scanner token.
	st, _ = req(t, "GET", "/v1/scanner/profile", tok, nil)
	if st != 200 {
		t.Fatalf("scanner profile = %d, want 200 (audience/role check)", st)
	}
}

func TestScannerLogoutRevokesBearer(t *testing.T) {
	login := func() (string, string) {
		st, b := req(t, "POST", "/v1/scanner/auth/login", "", map[string]string{"username": scannerUser, "password": scannerPass})
		tok, _ := b["access_token"].(string)
		refresh, _ := b["refresh_token"].(string)
		if st != 200 || tok == "" || refresh == "" {
			t.Fatalf("scanner login = %d", st)
		}
		return tok, refresh
	}
	refreshStatus := func(token string) int {
		r, err := http.NewRequest("POST", base()+"/v1/scanner/auth/refresh", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Refresh-Token", token)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	// Provision through the real admin route, then sign in after the assignment epoch changes.
	initial, _ := login()
	st, b := req(t, "GET", "/v1/scanner/profile", initial, nil)
	id, _ := dataMap(b)["id"].(string)
	if st != 200 || id == "" {
		t.Fatalf("scanner profile = %d", st)
	}
	admin := adminLogin(t)
	if st, _ = req(t, "POST", "/v1/admin/scanner-users/"+id+"/events", admin, map[string]string{"event_id": demoEventID}); st != 200 {
		t.Fatalf("assign scanner = %d", st)
	}
	if st, _ = req(t, "GET", "/v1/scanner/profile", initial, nil); st != 401 {
		t.Fatalf("assignment epoch did not fence old bearer: %d", st)
	}
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, path := range []string{"/v1/scanner/logout", "/v1/scanner/logout-all"} {
		t.Run(path, func(t *testing.T) {
			old, oldRefresh := login()
			other, otherRefresh := login()
			if st, _ := req(t, "POST", "/v1/scanner/session/start", old, map[string]string{"event_id": demoEventID}); st != 201 {
				t.Fatalf("start session = %d", st)
			}
			if st, _ := req(t, "POST", path, old, nil); st != 200 {
				t.Fatalf("logout = %d", st)
			}
			var active, refreshes int
			if err := db.QueryRow("SELECT count(*) FROM scanner_sessions WHERE scanner_id=$1 AND is_active AND end_time IS NULL", id).Scan(&active); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow("SELECT count(*) FROM refresh_sessions WHERE principal_type='scanner' AND principal_id=$1 AND revoked_at IS NULL", id).Scan(&refreshes); err != nil {
				t.Fatal(err)
			}
			if active != 0 || refreshes != 0 {
				t.Fatalf("logout left active=%d refresh=%d", active, refreshes)
			}
			for _, tok := range []string{old, other} {
				if st, _ := req(t, "GET", "/v1/scanner/profile", tok, nil); st != 401 {
					t.Errorf("revoked bearer profile = %d, want 401", st)
				}
				if st, _ := req(t, "POST", "/v1/scanner/session/start", tok, map[string]string{"event_id": demoEventID}); st != 401 {
					t.Errorf("revoked bearer session start = %d, want 401", st)
				}
			}
			for _, tok := range []string{oldRefresh, otherRefresh} {
				if st := refreshStatus(tok); st != 401 {
					t.Errorf("revoked refresh = %d", st)
				}
			}
			fresh, freshRefresh := login()
			if fresh == old {
				t.Fatal("fresh login reused bearer")
			}
			if st, _ := req(t, "GET", "/v1/scanner/profile", fresh, nil); st != 200 {
				t.Fatalf("fresh bearer profile = %d", st)
			}
			if st := refreshStatus(freshRefresh); st != 200 {
				t.Fatalf("fresh refresh = %d", st)
			}
			start := map[string]string{"event_id": demoEventID, "location": "  Main Gate  ", "notes": " Operator A "}
			st, started := req(t, "POST", "/v1/scanner/session/start", fresh, start)
			if st != 201 || dataMap(started)["location"] != "Main Gate" {
				t.Fatalf("fresh session with gate = %d", st)
			}
			for _, invalid := range []map[string]string{
				{"event_id": demoEventID, "location": strings.Repeat("x", 121)},
				{"event_id": demoEventID, "notes": strings.Repeat("x", 501)},
				{"event_id": demoEventID, "location": "Gate\x00A"},
				{"event_id": demoEventID, "location": "Gate\nA"},
				{"event_id": demoEventID, "scanner_id": id},
			} {
				if st, _ := req(t, "POST", "/v1/scanner/session/start", fresh, invalid); st != 400 {
					t.Fatalf("invalid session payload = %d", st)
				}
			}
			st, current := req(t, "GET", "/v1/scanner/session/current", fresh, nil)
			stored := dataMap(current)
			if st != 200 || stored["id"] != dataMap(started)["id"] || stored["location"] != "Main Gate" || stored["notes"] != "Operator A" {
				t.Fatal("invalid request replaced session or metadata did not survive reload")
			}
			// Issue a real complimentary ticket through the application for each case.
			raw := fmt.Sprintf("082%08d", time.Now().UnixNano()%100000000)
			if st, _ := req(t, "POST", "/v1/admin/events/"+demoEventID+"/comp-tickets", admin, map[string]any{"ticket_tier_id": regularTier, "phone_numbers": []string{raw}, "note": "scanner epoch e2e"}); st != 200 {
				t.Fatalf("comp issue = %d", st)
			}
			var ticketID, code string
			if err := db.QueryRow("SELECT t.id,t.qr_code_data FROM tickets t JOIN order_lines ol ON ol.id=t.order_line_id JOIN ticket_tiers tt ON tt.id=ol.ticket_tier_id WHERE tt.event_id=$1 AND t.status='active' ORDER BY t.created_at DESC LIMIT 1", demoEventID).Scan(&ticketID, &code); err != nil {
				t.Fatal(err)
			}
			payload := map[string]string{"event_id": demoEventID, "ticket_code": code}
			if st, _ := req(t, "POST", "/v1/scanner/validate", old, payload); st != 401 {
				t.Errorf("revoked bearer admission = %d", st)
			}
			var state string
			if err := db.QueryRow("SELECT status FROM tickets WHERE id=$1", ticketID).Scan(&state); err != nil || state != "active" {
				t.Fatalf("revoked bearer mutated ticket: %s %v", state, err)
			}
			st, b := req(t, "POST", "/v1/scanner/validate", fresh, payload)
			if st != 200 || b["valid"] != true {
				t.Fatalf("fresh bearer admission = %d valid=%v", st, b["valid"])
			}
			if err := db.QueryRow("SELECT status FROM tickets WHERE id=$1", ticketID).Scan(&state); err != nil || state != "redeemed" {
				t.Fatalf("fresh admission not durable: %s %v", state, err)
			}
			if st, _ := req(t, "GET", "/v1/scanner/profile", old, nil); st != 401 {
				t.Errorf("old bearer revived after login = %d", st)
			}
		})
	}

	// A refresh that wins before logout must still be revoked; one that loses
	// must not mint a new live refresh row. Exercise separate HTTP connections.
	for i := 0; i < 6; i++ {
		old, refresh := login()
		type outcome struct {
			status          int
			access, refresh string
			err             error
		}
		done := make(chan outcome, 1)
		go func() {
			r, e := http.NewRequest("POST", base()+"/v1/scanner/auth/refresh", strings.NewReader("{}"))
			if e != nil {
				done <- outcome{err: e}
				return
			}
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Refresh-Token", refresh)
			resp, e := http.DefaultClient.Do(r)
			if e != nil {
				done <- outcome{err: e}
				return
			}
			defer resp.Body.Close()
			var b map[string]any
			e = json.NewDecoder(resp.Body).Decode(&b)
			a, _ := b["access_token"].(string)
			r2, _ := b["refresh_token"].(string)
			done <- outcome{status: resp.StatusCode, access: a, refresh: r2, err: e}
		}()
		st, _ := req(t, "POST", "/v1/scanner/logout", old, nil)
		result := <-done
		if st != 200 || result.err != nil || (result.status != 200 && result.status != 401) {
			t.Fatalf("refresh/logout race %d: logout=%d refresh=%d err=%v", i, st, result.status, result.err)
		}
		if result.status == 200 {
			if result.access == "" || result.refresh == "" {
				t.Fatal("successful rotation missing tokens")
			}
			if st, _ := req(t, "GET", "/v1/scanner/profile", result.access, nil); st != 401 {
				t.Fatalf("race minted live access: %d", st)
			}
			if st := refreshStatus(result.refresh); st != 401 {
				t.Fatalf("race minted live refresh: %d", st)
			}
		}
		var count int
		if err := db.QueryRow("SELECT count(*) FROM refresh_sessions WHERE principal_type='scanner' AND principal_id=$1 AND revoked_at IS NULL", id).Scan(&count); err != nil || count != 0 {
			t.Fatalf("race left live refresh rows: %d %v", count, err)
		}
	}
}

func TestBuyerPaymentRecoveryOwnership(t *testing.T) {
	admin := adminLogin(t)
	// Only the dedicated disposable browser job retains the synthetic payment.
	keepFixture := os.Getenv("E2E_KEEP_FINANCE_FIXTURE") == "YES"
	if !keepFixture {
		restoreSettings(t, admin, "payment_reconcile_enabled")
	}
	// This fixture has no provider transaction. Disable the worker so it
	// cannot contact an external provider for a deliberately synthetic row.
	if st, _ := req(t, "PUT", "/v1/admin/settings", admin, map[string]string{"payment_reconcile_enabled": "false"}); st != 200 {
		t.Fatalf("disable fixture reconciliation = %d", st)
	}
	buyer := buyerToken(t)
	st, body := req(t, "POST", "/v1/orders", buyer, map[string]any{
		"event_id":    demoEventID,
		"order_lines": []map[string]any{{"ticket_tier_id": regularTier, "quantity": 1, "beneficiaries": []map[string]any{{"self": true}}}},
	})
	if st != 201 {
		t.Fatalf("reserve = %d", st)
	}
	id, _ := dataMap(body)["order_id"].(string)
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	// Test-only fixture: model a provider acknowledgement lost after durable
	// payment creation. No external payment request is made.
	var paymentID string
	err = db.QueryRow(`INSERT INTO payments(id,order_id,provider,provider_transaction_id,amount,currency,status,provider_response,created_at)
 SELECT gen_random_uuid(),id,'paystack',gen_random_uuid()::text,total_amount,currency,'pending',
 '{"reconciliation_overdue":true,"access_code":"private-test-marker"}'::jsonb,now()-interval '2 days' FROM orders WHERE id=$1 RETURNING id`, id).Scan(&paymentID)
	if err != nil {
		t.Fatal(err)
	}
	if !keepFixture {
		// Cleanup runs in reverse registration order, before the worker resumes.
		t.Cleanup(func() {
			result, err := db.Exec("DELETE FROM payments WHERE id=$1 AND order_id=$2 AND status='pending' AND provider_response->>'access_code'='private-test-marker'", paymentID, id)
			if err != nil {
				t.Errorf("remove synthetic payment: %v", err)
				return
			}
			if count, err := result.RowsAffected(); err != nil || count != 1 {
				t.Errorf("synthetic payment cleanup count = %d, err = %v", count, err)
			}
		})
	}
	check := func() {
		t.Helper()
		st, b := req(t, "GET", "/v1/orders/"+id, buyer, nil)
		if st != 200 {
			t.Fatalf("owned recovery = %d", st)
		}
		rows, ok := dataMap(b)["payment_recovery"].([]any)
		if !ok || len(rows) != 1 {
			t.Fatalf("missing recovery projection: %v", dataMap(b)["payment_recovery"])
		}
		row, ok := rows[0].(map[string]any)
		if !ok || row["payment_id"] != paymentID || row["status"] != "pending" || row["overdue"] != true || row["resolution_required"] != false {
			t.Fatalf("wrong recovery projection: %v", row)
		}
		encoded, _ := json.Marshal(b)
		if bytes.Contains(encoded, []byte("private-test-marker")) {
			t.Fatal("provider private evidence leaked")
		}
	}
	check()
	path := "/v1/admin/payments/overdue"
	st, listing := req(t, "GET", path+"?limit=100", admin, nil)
	if st != 200 {
		t.Fatalf("admin investigation queue = %d", st)
	}
	rows, ok := dataMap(listing)["payments"].([]any)
	if !ok {
		t.Fatal("missing investigation list")
	}
	found := false
	for _, value := range rows {
		row := value.(map[string]any)
		if row["id"] == paymentID {
			found = true
		}
	}
	if !found {
		t.Fatal("aged unresolved payment absent from investigation queue")
	}
	// Discovery is based on authoritative creation age, not a worker flag.
	if _, err := db.Exec("UPDATE payments SET provider_response=provider_response-'reconciliation_overdue' WHERE id=$1", paymentID); err != nil {
		t.Fatal(err)
	}
	st, unmarked := req(t, "GET", path+"?limit=100", admin, nil)
	if st != 200 {
		t.Fatalf("unmarked overdue list = %d", st)
	}
	found = false
	for _, value := range dataMap(unmarked)["payments"].([]any) {
		if value.(map[string]any)["id"] == paymentID {
			found = true
		}
	}
	if !found {
		t.Fatal("never-observed payment absent from investigation queue")
	}
	if _, err := db.Exec(`UPDATE payments SET provider_response=provider_response||'{"reconciliation_overdue":true}'::jsonb WHERE id=$1`, paymentID); err != nil {
		t.Fatal(err)
	}

	encoded, _ := json.Marshal(listing)
	if bytes.Contains(encoded, []byte("private-test-marker")) {
		t.Fatal("private provider evidence leaked in admin list")
	}
	if st, _ := req(t, "GET", path, buyer, nil); st != 401 && st != 403 {
		t.Fatalf("buyer admin investigation = %d", st)
	}
	if st, _ := req(t, "GET", path+"?limit=101", admin, nil); st != 400 {
		t.Fatalf("invalid limit = %d", st)
	}
	if st, _ := req(t, "POST", "/v1/admin/payments/"+paymentID+"/resolve", admin, map[string]string{"action": "regrant", "reason": "test unconfirmed payment"}); st != 409 {
		t.Fatalf("unconfirmed payment regrant = %d", st)
	}
	var amount float64
	if err := db.QueryRow("SELECT total_amount FROM orders WHERE id=$1", id).Scan(&amount); err != nil {
		t.Fatal(err)
	}
	if st, _ := req(t, "POST", "/v1/admin/orders/"+id+"/confirm-payment", admin, map[string]any{"payment_reference": "test-bank-reference", "amount": amount, "reason": "isolated test of unresolved payment fence"}); st != 409 {
		t.Fatalf("manual confirmation bypass = %d", st)
	}
	var state string
	if err := db.QueryRow("SELECT status FROM orders WHERE id=$1", id).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("manual confirmation changed order: %s %v", state, err)
	}
	other := buyerToken(t)
	if st, _ := req(t, "GET", "/v1/orders/"+id, other, nil); st != 403 {
		t.Fatalf("foreign recovery = %d", st)
	}
	if st, _ := req(t, "POST", "/v1/orders/"+id+"/cancel", buyer, nil); st != 200 {
		t.Fatalf("cancel test hold = %d", st)
	}
	check()
}

func TestReservationRecoveryAndQueueGate(t *testing.T) {
	buyer := buyerToken(t)
	admin := adminLogin(t)
	restoreSettings(t, admin, "booking_fee_percentage", "waiting_room_enabled", "waiting_room_event_ids")
	if st, _ := req(t, "PUT", "/v1/admin/settings", admin, map[string]string{"booking_fee_percentage": "2.5"}); st != 200 {
		t.Fatalf("set fee %d", st)
	}
	key := fmt.Sprintf("reservation-e2e-%d", time.Now().UnixNano())
	headers := map[string]string{"Idempotency-Key": key}
	body := map[string]any{"order_lines": []map[string]any{{"ticket_tier_id": regularTier, "quantity": 1, "beneficiaries": []map[string]any{{"self": true}}}}}
	// Reject a stale price before holding inventory. Correcting the quote with
	// the same request key must still be able to create exactly one reservation.
	quote := map[string]any{"currency": "NGN", "unit_prices_minor": map[string]int{regularTier: regularPrice*100 + 1}}
	body["expected_prices"] = quote
	if st, b := req(t, "POST", "/v1/orders", buyer, body, headers); st != 409 || b["code"] != "PRICE_CHANGED" {
		t.Fatalf("stale quote: status=%d code=%v", st, b["code"])
	}
	quote["unit_prices_minor"] = map[string]int{regularTier: regularPrice * 100}
	quote["currency"] = "USD"
	if st, b := req(t, "POST", "/v1/orders", buyer, body, headers); st != 409 || b["code"] != "PRICE_CHANGED" {
		t.Fatalf("wrong currency: status=%d code=%v", st, b["code"])
	}
	quote["currency"] = "NGN"
	// Concurrent identical submissions must converge on one order/hold.
	var wg sync.WaitGroup
	type result struct {
		status int
		id     string
	}
	results := make(chan result, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, b := req(t, "POST", "/v1/orders", buyer, body, headers)
			id, _ := dataMap(b)["order_id"].(string)
			results <- result{st, id}
		}()
	}
	wg.Wait()
	close(results)
	id := ""
	for r := range results {
		if r.status != 201 || r.id == "" {
			t.Fatalf("reservation response %v", r)
		}
		if id != "" && id != r.id {
			t.Fatal("duplicate reservation")
		}
		id = r.id
	}
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err = db.QueryRow("SELECT count(*) FROM inventory_holds WHERE order_id=$1", id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("hold count %d: %v", n, err)
	}
	if _, err = db.Exec("UPDATE orders SET meta_info=meta_info-'reservation_request_fingerprint' WHERE id=$1", id); err == nil {
		t.Fatal("reservation fingerprint was mutable")
	}
	changed := map[string]any{"order_lines": []map[string]any{{"ticket_tier_id": regularTier, "quantity": 2, "beneficiaries": []map[string]any{{"self": true}, {"self": true}}}}}
	if st, _ := req(t, "POST", "/v1/orders", buyer, changed, headers); st != 409 {
		t.Fatalf("changed request = %d", st)
	}
	// A recovered hold keeps its original terms even if the catalogue changed.
	quote["unit_prices_minor"] = map[string]int{regularTier: regularPrice*100 + 1}
	// Enable queue after the original order: a replay must not need new admission,
	// but a new key must not bypass the gate by omitting event_id.
	if st, b := req(t, "PUT", "/v1/admin/settings", admin, map[string]string{"waiting_room_enabled": "true", "waiting_room_event_ids": demoEventID}); st != 200 {
		t.Fatalf("enable queue = %d %v", st, b)
	}
	if st, b := req(t, "POST", "/v1/orders", buyer, body, headers); st != 201 || dataMap(b)["order_id"] != id {
		t.Fatalf("replay after gate = %d %v", st, b)
	}
	st, replay := req(t, "POST", "/v1/orders", buyer, body, headers)
	if st != 201 {
		t.Fatalf("replay %d", st)
	}
	snapshot, _ := dataMap(replay)["order"].(map[string]any)
	if snapshot["booking_fee"] != regularPrice*0.025 || dataMap(replay)["total_amount"] != regularPrice*1.025 {
		t.Fatalf("replay fee/total mismatch %v", snapshot)
	}
	if st, b := req(t, "POST", "/v1/orders", buyer, body, map[string]string{"Idempotency-Key": key + "-new"}); st != 403 || b["code"] != "QUEUE_REQUIRED" {
		t.Fatalf("omitted event gate = %d %v", st, b)
	}
	other := buyerToken(t)
	if st, b := req(t, "POST", "/v1/orders", other, body, headers); st != 403 || b["code"] != "QUEUE_REQUIRED" {
		t.Fatalf("cross-account replay = %d %v", st, b)
	}
	if st, _ := req(t, "POST", "/v1/orders/"+id+"/cancel", buyer, nil); st != 200 {
		t.Fatalf("cancel queue test hold = %d", st)
	}
}
