//go:build e2e

package e2e

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

const scannerAccounts = "/v1/admin/scanner-users"

type gateAccount struct {
	id, username, password string
}

func newGateRequest(role string) (gateAccount, map[string]any) {
	user := gateAccount{username: "gate" + uuid.NewString()[:12], password: uuid.NewString() + "Aa1!"}
	return user, map[string]any{"username": user.username, "name": "QA gate", "email": user.username + "@example.com", "password": user.password, "role": role, "event_ids": []string{demoEventID}}
}

func createGate(t *testing.T, admin, role string, grants []string) gateAccount {
	t.Helper()
	user, payload := newGateRequest(role)
	if grants != nil {
		payload["permissions"] = grants
	}
	st, b := req(t, "POST", scannerAccounts, admin, payload)
	user.id, _ = dataMap(b)["id"].(string)
	if st != 201 || user.id == "" {
		t.Fatalf("scanner create = %d", st)
	}
	return user
}

func (user gateAccount) login(t *testing.T) string {
	t.Helper()
	st, b := req(t, "POST", "/v1/scanner/auth/login", "", map[string]string{"username": user.username, "password": user.password})
	token, _ := b["access_token"].(string)
	if st != 200 || token == "" {
		t.Fatalf("scanner login = %d", st)
	}
	return token
}

func TestScannerRosterReview(t *testing.T) {
	admin := adminLogin(t)
	gate := createGate(t, admin, "scanner_operator", []string{})
	list := func(query string) []any {
		t.Helper()
		st, b := req(t, "GET", scannerAccounts+query, admin, nil)
		rows, ok := dataMap(b)["scannerUsers"].([]any)
		if st != 200 || !ok {
			t.Fatalf("scanner roster status %d", st)
		}
		return rows
	}
	rows := list("?limit=1")
	if len(rows) != 1 {
		t.Fatal("scanner page missing")
	}
	row := rows[0].(map[string]any)
	grants, ok := row["effective_permissions"].([]any)
	events, _ := row["assigned_events"].([]any)
	if row["id"] != gate.id || !ok || len(grants) != 0 || len(events) != 1 || events[0].(map[string]any)["event_id"] != demoEventID || row["password_hash"] != nil {
		t.Fatal("scanner grants or assignment incorrect")
	}
	if st, _ := req(t, "DELETE", scannerAccounts+"/"+gate.id, admin, nil); st != 200 && st != 204 {
		t.Fatalf("delete status %d", st)
	}
	for _, item := range list("") {
		if item.(map[string]any)["id"] == gate.id {
			t.Fatal("deleted scanner listed by default")
		}
	}
	inactive := list("?status=inactive&limit=1")
	if len(inactive) != 1 || inactive[0].(map[string]any)["id"] != gate.id {
		t.Fatal("missing inactive scanner")
	}
	if st, _ := req(t, "GET", scannerAccounts+"?status=unknown", admin, nil); st != 400 {
		t.Fatalf("invalid status accepted %d", st)
	}
}

func TestScannerGrantLifecycle(t *testing.T) {
	admin := adminLogin(t)
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	start := map[string]string{"event_id": demoEventID}
	for _, tc := range []struct {
		label, role  string
		grants, want []string
		session      int
	}{
		{"omitted", "scanner_operator", nil, []string{"scan_tickets", "manual_entry"}, 201},
		{"empty", "scanner_operator", []string{}, []string{}, 403},
		{"restricted", "scanner_supervisor", []string{"scan_tickets"}, []string{"scan_tickets"}, 201},
		{"incompatible", "scanner_supervisor", []string{"scan_tickets", "view_reports"}, []string{"scan_tickets", "view_reports"}, 201},
	} {
		t.Run(tc.label, func(t *testing.T) {
			u := createGate(t, admin, tc.role, tc.grants)
			path := scannerAccounts + "/" + u.id
			check := func(name, role string) {
				t.Helper()
				st, b := req(t, "GET", path, admin, nil)
				got := dataMap(b)
				p, _ := json.Marshal(got["permissions"])
				expected, _ := json.Marshal(tc.want)
				if st != 200 || got["role"] != role || got["name"] != name || got["permissions_explicit"] != true || string(p) != string(expected) {
					t.Errorf("readback HTTP %d role=%v name=%v permissions=%s explicit=%v, expected %s", st, got["role"], got["name"], p, got["permissions_explicit"], expected)
				}
				var stored []byte
				var explicit bool
				var perms []string
				if err := db.QueryRow("SELECT permissions,permissions_explicit FROM scanner_users WHERE id=$1", u.id).Scan(&stored, &explicit); err != nil {
					t.Fatal(err)
				}
				if json.Unmarshal(stored, &perms) != nil || !explicit || !reflect.DeepEqual(perms, tc.want) {
					t.Errorf("stored permissions=%s explicit=%v want %s", stored, explicit, expected)
				}
			}
			check("QA gate", tc.role)
			if st, _ := req(t, "PUT", path, admin, map[string]string{"name": "Edited gate"}); st != 200 {
				t.Errorf("rename = %d", st)
			}
			check("Edited gate", tc.role)
			tok := u.login(t)
			if st, _ := req(t, "POST", "/v1/scanner/session/start", tok, start); st != tc.session {
				t.Errorf("session = %d want %d", st, tc.session)
			}
			if st, _ := req(t, "GET", path, tok, nil); st != 401 && st != 403 {
				t.Errorf("scanner access to admin route = %d", st)
			}
			if st, _ := req(t, "PUT", path, admin, map[string]any{"permissions": []string{"manual_entry"}}); st != 400 {
				t.Errorf("unauthorised edit field = %d", st)
			}
			if tc.role != "scanner_supervisor" {
				return
			}
			st, b := req(t, "PUT", path, admin, map[string]string{"name": "New role", "role": "scanner_operator"})
			if tc.label == "incompatible" {
				if st != 409 || b["code"] != "SCANNER_ROLE_PERMISSIONS_CONFLICT" {
					t.Errorf("role conflict = %d code=%v", st, b["code"])
				}
				check("Edited gate", tc.role)
				return
			}
			if st != 200 {
				t.Fatalf("compatible downgrade = %d", st)
			}
			check("New role", "scanner_operator")
			if st, _ := req(t, "GET", "/v1/scanner/profile", tok, nil); st != 401 {
				t.Errorf("old token after role change = %d", st)
			}
			fresh := u.login(t)
			if st, _ := req(t, "POST", "/v1/scanner/session/start", fresh, start); st != 201 {
				t.Fatalf("fresh start = %d", st)
			}
			if st, _ := req(t, "POST", "/v1/scanner/validate", fresh, map[string]string{"ticket_code": "TIX-ABC123-XYZ789", "event_id": demoEventID}); st != 403 {
				t.Errorf("manual entry with scan only = %d", st)
			}
		})
	}
	for i, grants := range []any{nil, []string{"scan_tickets", "scan_tickets"}, []string{"manage_settings"}} {
		t.Run(fmt.Sprintf("invalid_%d", i), func(t *testing.T) {
			u, p := newGateRequest("scanner_operator")
			p["permissions"] = grants
			if st, _ := req(t, "POST", scannerAccounts, admin, p); st != 400 {
				t.Errorf("invalid create = %d, want 400", st)
			}
			var count int
			if err := db.QueryRow("SELECT count(*) FROM scanner_users WHERE username=$1", u.username).Scan(&count); err != nil || count != 0 {
				t.Errorf("unexpected persistence: %d, %v", count, err)
			}
		})
	}
}

func TestScannerTwoGatesOneAdmission(t *testing.T) {
	admin := adminLogin(t)
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var sessions, tokens [2]string
	for i := range sessions {
		gate := createGate(t, admin, "scanner_operator", []string{"scan_tickets"})
		tokens[i] = gate.login(t)
		st, b := req(t, "POST", "/v1/scanner/session/start", tokens[i], map[string]string{"event_id": demoEventID})
		sessions[i], _ = dataMap(b)["id"].(string)
		if st != 201 || sessions[i] == "" {
			t.Fatalf("gate %d start = %d", i, st)
		}
	}
	note := "scanner contention " + uuid.NewString()
	phone := fmt.Sprintf("083%08d", time.Now().UnixNano()%100000000)
	st, b := req(t, "POST", "/v1/admin/events/"+demoEventID+"/comp-tickets", admin, map[string]any{"ticket_tier_id": regularTier, "phone_numbers": []string{phone}, "note": note})
	if st != 200 || dataMap(b)["issued"] != float64(1) {
		t.Fatalf("comp issue = %d", st)
	}
	var id, qr string
	if err := db.QueryRow("SELECT t.id,t.qr_code_data FROM tickets t JOIN order_lines ol ON ol.id=t.order_line_id JOIN orders o ON o.id=ol.order_id WHERE ol.ticket_tier_id=$1 AND t.status='active' AND o.meta_info->>'comp_note'=$2", regularTier, note).Scan(&id, &qr); err != nil {
		t.Fatal(err)
	}

	// Pause all requests until both gates have a live assigned session.
	const attempts = 16
	start := make(chan struct{})
	type result struct {
		status              int
		accepted, duplicate bool
	}
	results := make(chan result, attempts)
	payload, err := json.Marshal(map[string]string{"ticket_code": qr, "event_id": demoEventID})
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	for i := 0; i < attempts; i++ {
		r, err := http.NewRequest(http.MethodPost, base()+"/v1/scanner/validate", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+tokens[i%2])
		r.Header.Set("Content-Type", "application/json")
		go func() {
			var outcome result
			defer func() { results <- outcome }()
			<-start
			response, err := client.Do(r)
			if err != nil {
				t.Errorf("scan request: %v", err)
				return
			}
			defer response.Body.Close()
			var body struct {
				Valid     bool `json:"valid"`
				Duplicate bool `json:"already_validated"`
			}
			if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
				t.Errorf("scan response: %v", err)
				return
			}
			outcome = result{response.StatusCode, body.Valid, body.Duplicate}
		}()
	}
	close(start)
	accepted := 0
	for i := 0; i < attempts; i++ {
		r := <-results
		if r.status != 200 || r.accepted == r.duplicate {
			t.Errorf("unexpected scan result %+v", r)
		}
		if r.accepted {
			accepted++
		}
	}
	if accepted != 1 {
		t.Errorf("accepted = %d, want exactly one", accepted)
	}
	var state string
	if err := db.QueryRow("SELECT status FROM tickets WHERE id=$1", id).Scan(&state); err != nil || state != "redeemed" {
		t.Fatalf("ticket status %s, err %v", state, err)
	}
	totalValid := 0
	for i, session := range sessions {
		var scans, valid, invalid, audits, admits, duplicates int
		if err := db.QueryRow("SELECT scans_count,valid_scans,invalid_scans FROM scanner_sessions WHERE id=$1", session).Scan(&scans, &valid, &invalid); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow("SELECT count(*),count(*) FILTER (WHERE validation_result='valid'),count(*) FILTER (WHERE validation_result='already_redeemed') FROM ticket_validations WHERE ticket_id=$1 AND session_id=$2", id, session).Scan(&audits, &admits, &duplicates); err != nil {
			t.Fatal(err)
		}
		if scans != attempts/2 || scans != audits || valid != admits || invalid != duplicates || valid+invalid != scans {
			t.Errorf("gate %d counts=%d/%d/%d audits=%d/%d/%d", i, scans, valid, invalid, audits, admits, duplicates)
		}
		totalValid += valid
	}
	if totalValid != 1 {
		t.Errorf("total accepted count = %d", totalValid)
	}
}
