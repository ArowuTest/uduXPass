//go:build e2e

package e2e

import (
	"database/sql"
	"sync"
	"sync/atomic"
	"testing"

	_ "github.com/lib/pq"
)

func TestWebhookReceiptConcurrentClaimIsSingleWinner(t *testing.T) {
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const claim = `INSERT INTO webhook_receipts
		(id, provider, event_key, event_type, body_sha256, status, locked_until)
		VALUES (gen_random_uuid(), 'e2e', 'concurrent-claim', 'e2e.test', repeat('a', 64), 'processing', NOW() + interval '5 minutes')
		ON CONFLICT (provider, event_key) DO NOTHING`
	var winners atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, execErr := db.Exec(claim)
			if execErr != nil {
				t.Errorf("claim receipt: %v", execErr)
				return
			}
			if rows, _ := result.RowsAffected(); rows == 1 {
				winners.Add(1)
			}
		}()
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("claim winners=%d, want exactly 1", winners.Load())
	}

	if _, err := db.Exec(`UPDATE webhook_receipts SET status='failed', locked_until=NULL WHERE provider='e2e' AND event_key='concurrent-claim'`); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	var attempts int
	err = db.QueryRow(`UPDATE webhook_receipts SET status='processing', attempts=attempts+1,
		locked_until=NOW()+interval '5 minutes'
		WHERE provider='e2e' AND event_key='concurrent-claim' AND status='failed'
		RETURNING attempts`).Scan(&attempts)
	if err != nil || attempts != 2 {
		t.Fatalf("retry failed receipt: attempts=%d err=%v", attempts, err)
	}
}
