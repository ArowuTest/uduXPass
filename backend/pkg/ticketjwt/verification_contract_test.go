package ticketjwt

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func testSignerVerifier(t *testing.T) (*Signer, *Verifier) {
	t.Helper()
	privatePEM, _, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := NewSignerFromPEM(privatePEM)
	if err != nil {
		t.Fatal(err)
	}
	return signer, NewVerifierFromSigner(signer)
}

func TestVerifierAcceptsCanonicalTicketContract(t *testing.T) {
	signer, verifier := testSignerVerifier(t)
	ticketID := uuid.New()
	token, err := signer.Sign(ticketID, uuid.New(), "TIX-ABC123-ABCDEF00000040008000000000000001", uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	claims, err := verifier.Verify(token)
	if err != nil {
		t.Fatalf("canonical ticket rejected: %v", err)
	}
	if claims.TicketID != ticketID.String() || claims.Subject != ticketID.String() || claims.Issuer != "uduxpass-tickets" {
		t.Fatalf("unexpected canonical claims: %+v", claims)
	}
}

func TestVerifierRejectsWrongIssuerOrSubject(t *testing.T) {
	signer, verifier := testSignerVerifier(t)
	ticketID := uuid.New()
	eventID := uuid.New()
	orderLineID := uuid.New()

	for _, tc := range []struct {
		name    string
		issuer  string
		subject string
	}{
		{name: "wrong issuer", issuer: "some-other-token-family", subject: ticketID.String()},
		{name: "wrong subject", issuer: "uduxpass-tickets", subject: uuid.New().String()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := &Claims{
				TicketID:     ticketID.String(),
				EventID:      eventID.String(),
				SerialNumber: "TIX-ABC123-ABCDEF00000040008000000000000001",
				OrderLineID:  orderLineID.String(),
				RegisteredClaims: jwt.RegisteredClaims{
					IssuedAt: jwt.NewNumericDate(time.Now()),
					Issuer:   tc.issuer,
					Subject:  tc.subject,
				},
			}
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
			signed, err := token.SignedString(signer.privateKey)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := verifier.Verify(signed); err == nil {
				t.Fatalf("expected %s token to be rejected", tc.name)
			}
		})
	}
}

func TestVerifierRejectsRSAAlgorithmSubstitution(t *testing.T) {
	signer, verifier := testSignerVerifier(t)
	ticketID := uuid.New()
	claims := &Claims{
		TicketID:     ticketID.String(),
		EventID:      uuid.New().String(),
		SerialNumber: "TIX-ABC123-ABCDEF00000040008000000000000001",
		OrderLineID:  uuid.New().String(),
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt: jwt.NewNumericDate(time.Now()),
			Issuer:   "uduxpass-tickets",
			Subject:  ticketID.String(),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS512, claims)
	signed, err := token.SignedString(signer.privateKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.Verify(signed); err == nil {
		t.Fatal("expected RS512 ticket token to be rejected by exact-RS256 verifier")
	}
}
