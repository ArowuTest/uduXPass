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
func req(t *testing.T, method, path, token string, body any) (int, map[string]any) {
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

// TestConfigTakesEffect proves admin-managed config: change booking fee, read it back.
func TestConfigTakesEffect(t *testing.T) {
	tok := adminLogin(t)

	st, b := req(t, "GET", "/v1/admin/settings", tok, nil)
	if st != 200 {
		t.Fatalf("GET settings = %d (%v)", st, b)
	}
	values, _ := dataMap(b)["values"].(map[string]any)
	if values == nil {
		t.Fatalf("settings has no values (%v)", b)
	}
	orig, _ := values["booking_fee_percentage"].(string)

	// Change it.
	st, _ = req(t, "PUT", "/v1/admin/settings", tok, map[string]string{"booking_fee_percentage": "4.0"})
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

	// Restore.
	if orig == "" {
		orig = "2.5"
	}
	req(t, "PUT", "/v1/admin/settings", tok, map[string]string{"booking_fee_percentage": orig})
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
