// Package eventtime renders ticket schedules independently of the host clock.
package eventtime

import (
	"strings"
	"time"
)

// Format follows the event page until the venue has an explicit time zone.
// Do not infer a zone from the recipient's device or the delivery server.
func Format(at time.Time, country *string) string {
	if at.IsZero() {
		return "To be announced"
	}
	zone := time.UTC
	if country != nil {
		switch strings.ToLower(strings.TrimSpace(*country)) {
		case "ng", "nga", "nigeria":
			zone = time.FixedZone("WAT", 3600)
		}
	}
	return at.In(zone).Format("2 Jan 2006, 15:04 MST")
}
