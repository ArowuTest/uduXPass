package main

import (
	"errors"
	"testing"

	"github.com/lib/pq"
)

// Guards the schema-drift tolerance: duplicate/already-exists DDL errors must be
// treated as benign (mark applied + continue) so an unrecorded-but-applied
// migration cannot crash-loop the deploy, while real errors still fail.
func TestIsAlreadyAppliedDDLError(t *testing.T) {
	benign := []pq.ErrorCode{"42701", "42P07", "42710", "42723", "42P06", "42P04"}
	for _, code := range benign {
		if !isAlreadyAppliedDDLError(&pq.Error{Code: code}) {
			t.Errorf("expected code %s to be treated as benign", code)
		}
	}

	fatal := []error{
		&pq.Error{Code: "42601"},  // syntax_error
		&pq.Error{Code: "23505"},  // unique_violation (data, not schema)
		&pq.Error{Code: "42P01"},  // undefined_table
		errors.New("plain error"), // non-pq
	}
	for _, e := range fatal {
		if isAlreadyAppliedDDLError(e) {
			t.Errorf("expected %v to be treated as fatal", e)
		}
	}
}
