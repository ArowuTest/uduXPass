package sms

import (
	"context"
	"errors"
	"log"
	"strings"
)

// LogSender writes outgoing SMS content (including OTP codes) to the process
// log stream instead of an external carrier. On Render this means the code an
// operator needs is readable from the service's live log tail — useful for a
// staging environment that has deliberately deferred picking/paying for a
// real SMS vendor until go-live, without silently disabling OTP delivery
// altogether (SMS_PROVIDER=disabled is a distinct, always-available choice).
type LogSender struct{}

func init() {
	RegisterProvider("log", func(getenv EnvGetter) (Sender, error) {
		environment := strings.ToLower(strings.TrimSpace(getenv("ENV")))
		if environment == "production" {
			return nil, errors.New("sms: the log provider prints OTP codes in plaintext and is not permitted when ENV=production")
		}
		return &LogSender{}, nil
	})
}

func (s *LogSender) Send(ctx context.Context, phone, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	phone = strings.TrimSpace(phone)
	message = strings.TrimSpace(message)
	if phone == "" || message == "" {
		return errors.New("phone and message are required")
	}
	log.Printf("[sms:log] to=%s message=%q", phone, message)
	return nil
}
