package email

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestSignedAttendeePDFHasIsolatedSMTPRecipientAndAttachment(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("EMAIL_DELIVERY_DISABLED", "false")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	messages := make(chan string, 1)
	serverErrors := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverErrors <- err
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		send := func(msg string) error {
			if _, err := writer.WriteString(msg); err != nil {
				return err
			}
			return writer.Flush()
		}
		if err := send("220 localhost ESMTP test\r\n"); err != nil {
			serverErrors <- err
			return
		}
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				serverErrors <- err
				return
			}
			upper := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				err = send("250-localhost\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(upper, "AUTH PLAIN"):
				err = send("235 2.7.0 Authentication successful\r\n")
			case strings.HasPrefix(upper, "MAIL FROM:"), strings.HasPrefix(upper, "RCPT TO:"):
				err = send("250 2.1.0 OK\r\n")
			case upper == "DATA":
				err = send("354 Send message\r\n")
				if err != nil {
					break
				}
				var body strings.Builder
				for {
					next, readErr := reader.ReadString('\n')
					if readErr != nil {
						serverErrors <- readErr
						return
					}
					if next == ".\r\n" {
						break
					}
					body.WriteString(next)
				}
				messages <- body.String()
				err = send("250 2.0.0 Accepted\r\n")
			case upper == "QUIT":
				_ = send("221 Goodbye\r\n")
				return
			default:
				serverErrors <- fmt.Errorf("unexpected SMTP command %q", upper)
				return
			}
			if err != nil {
				serverErrors <- err
				return
			}
		}
	}()

	guest := entities.NewGoogleUser("verified-guest@example.test", "Verified", "Guest")
	event := entities.NewEvent(uuid.New(), "Recipient Lab Event", "recipient-lab-event",
		time.Now().UTC().Add(48*time.Hour), "Testing Arena", "1 Venue Way", "Lagos", "Nigeria")
	line := entities.NewOrderLine(uuid.New(), uuid.New(), 1, 1200)
	line.TicketTierName = "Standard"
	serial := entities.GenerateTicketSerial(event.ID, uuid.New())
	ticket := entities.NewTicket(line.ID, serial, "signed.jwt.token.for.stub")
	ticket.OrderID = line.OrderID
	ordinal := 1
	ticket.BeneficiaryUserID = &guest.ID
	ticket.BeneficiaryOrdinal = &ordinal
	smtp := &SMTPEmailService{
		host:     "127.0.0.1",
		port:     strconv.Itoa(listener.Addr().(*net.TCPAddr).Port),
		username: "test-user", password: "test-password", from: "tickets@uduxpass.test",
	}
	if err := smtp.SendAttendeeTicketPDFEmail(context.Background(), guest,
		[]*entities.Ticket{ticket}, []*entities.OrderLine{line}, event); err != nil {
		t.Fatalf("real localhost SMTP MIME handoff failed: %v", err)
	}
	select {
	case content := <-messages:
		if !strings.Contains(content, "To: "+*guest.Email) ||
			!strings.Contains(content, "Subject: Your uduXPass admission tickets for Recipient Lab Event") ||
			!strings.Contains(content, "Content-Type: application/pdf") ||
			!strings.Contains(content, serial+".pdf") ||
			strings.Contains(content, "Order Confirmation") ||
			strings.Contains(content, "Order ID:") ||
			strings.Contains(content, "Payment Reference") {
			t.Fatalf("recipient PDF MIME message missing valid attachment or disclosed financial receipt: %s", content[:min(len(content), 650)])
		}
	case err := <-serverErrors:
		t.Fatalf("mock SMTP server failed: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("SMTP accepted email but no message was captured")
	}
}
