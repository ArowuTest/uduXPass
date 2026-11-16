package email

import "fmt"

// rejectUnsafeMailHeaders stops CRLF/control-byte header injection in user-
// controlled Event names, profile addresses and configured sender names.
// It must run even in email-disabled environments so tests cannot produce a
// false green that would become exploitable when SMTP is enabled.
func rejectUnsafeMailHeaders(values ...string) error {
	for _, value := range values {
		for _, r := range value {
			if r == '\r' || r == '\n' || r == 0 || r == 127 || (r < 32 && r != '\t') {
				return fmt.Errorf("unsafe SMTP header content")
			}
		}
	}
	return nil
}
