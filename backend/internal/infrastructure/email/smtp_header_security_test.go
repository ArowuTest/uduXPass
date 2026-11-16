package email

import "testing"

func TestEmailRejectsHeaderInjectionBeforeSMTPDisabledShortCircuit(t *testing.T) {
	t.Setenv("ENV", "development")
	t.Setenv("EMAIL_DELIVERY_DISABLED", "true")
	mail := &SMTPEmailService{}
	for _, tc := range []struct{ to, subject string }{
		{"victim@example.test", "Concert\r\nBcc: attacker@example.test"},
		{"victim@example.test\nBcc: attacker@example.test", "Tickets"},
		{"victim@example.test", "Concert\x00Bcc"},
	} {
		if err := mail.sendEmailWithAttachments(tc.to, tc.subject, "<p>Safe</p>", nil); err == nil {
			t.Fatalf("attachment email accepted injected header %q %q", tc.to, tc.subject)
		}
		if err := mail.sendEmail(tc.to, tc.subject, "<p>Safe</p>"); err == nil {
			t.Fatalf("HTML email accepted injected header %q %q", tc.to, tc.subject)
		}
	}
}
