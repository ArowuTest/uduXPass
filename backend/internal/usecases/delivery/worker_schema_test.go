package delivery

import (
	"fmt"
	"testing"

	"github.com/lib/pq"
)

func TestIsUndefinedRelation(t *testing.T) {
	t.Parallel()

	undefined := &pq.Error{Code: "42P01", Message: `relation "delivery_jobs" does not exist`}
	if !isUndefinedRelation(undefined) {
		t.Fatal("expected undefined-table PostgreSQL error to be treated as fatal schema drift")
	}
	if !isUndefinedRelation(fmt.Errorf("claim delivery jobs: %w", undefined)) {
		t.Fatal("expected wrapped undefined-table error to be detected")
	}
	if isUndefinedRelation(&pq.Error{Code: "08006", Message: "connection failure"}) {
		t.Fatal("transient database failures must not be misclassified as missing schema")
	}
	if isUndefinedRelation(fmt.Errorf("ordinary error")) {
		t.Fatal("non-PostgreSQL errors must not be misclassified as missing schema")
	}
}
