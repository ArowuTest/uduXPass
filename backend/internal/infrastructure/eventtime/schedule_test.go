package eventtime

import (
	"testing"
	"time"
)

func TestSchedule(t *testing.T) {
	at := time.Date(2030, 6, 1, 16, 30, 0, 0, time.FixedZone("source", -7*3600))
	for _, country := range []string{"NG", " nga ", "Nigeria"} {
		if got := Format(at, &country); got != "2 Jun 2030, 00:30 WAT" {
			t.Error(got)
		}
	}
	uk := "GB"
	for _, country := range []*string{nil, &uk} {
		if got := Format(at, country); got != "1 Jun 2030, 23:30 UTC" {
			t.Error(got)
		}
	}
}
