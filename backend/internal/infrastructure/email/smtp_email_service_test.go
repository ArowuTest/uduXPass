package email

import (
	"strings"
	"testing"
)

func TestSendEmailWithAttachmentsFailsInProductionWhenSMTPMissing(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("EMAIL_DELIVERY_DISABLED", "false")

	service := &SMTPEmailService{}
	err := service.sendEmailWithAttachments("buyer@example.com", "Your tickets", "<p>Tickets</p>", nil)
	if err == nil {
		t.Fatal("expected production attachment email to fail when SMTP is not configured")
	}
	if !strings.Contains(err.Error(), "SMTP is not configured") {
		t.Fatalf("expected SMTP configuration error, got %v", err)
	}
}

func TestSendEmailWithAttachmentsCanBeExplicitlyDisabled(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("EMAIL_DELIVERY_DISABLED", "true")

	service := &SMTPEmailService{}
	if err := service.sendEmailWithAttachments("buyer@example.com", "Your tickets", "<p>Tickets</p>", nil); err != nil {
		t.Fatalf("expected disabled production email delivery to be a no-op, got %v", err)
	}
}

func TestSendEmailWithAttachmentsRejectsPartialSMTPConfig(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("EMAIL_DELIVERY_DISABLED", "false")

	service := &SMTPEmailService{host: "smtp.example.com", port: "587", from: "tickets@example.com"}
	err := service.sendEmailWithAttachments("buyer@example.com", "Your tickets", "<p>Tickets</p>", nil)
	if err == nil {
		t.Fatal("expected partial SMTP configuration to fail")
	}
	if !strings.Contains(err.Error(), "SMTP is partially configured") {
		t.Fatalf("expected partial SMTP configuration error, got %v", err)
	}
}
