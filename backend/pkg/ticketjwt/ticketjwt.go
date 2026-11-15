package ticketjwt

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Claims are the fields embedded in every ticket QR code JWT.
// Signed with RSA-2048 private key (backend only).
// Verified with RSA public key (scanner — cannot forge).
type Claims struct {
	TicketID     string `json:"tid"`
	EventID      string `json:"eid"`
	SerialNumber string `json:"sn"`
	OrderLineID  string `json:"olid"`
	jwt.RegisteredClaims
}

// Signer signs ticket JWTs with an RSA-2048 private key.
// Only the backend payment service holds a Signer.
type Signer struct {
	privateKey *rsa.PrivateKey
}

// Verifier verifies ticket JWTs using the RSA public key.
// Scanners and any read-only service hold a Verifier — they cannot forge tokens.
type Verifier struct {
	publicKey *rsa.PublicKey
}

// NewSignerFromPEM creates a Signer from a PEM-encoded RSA private key.
// The PEM may contain literal \n escape sequences (common when stored in env vars)
// or actual newlines — both are handled.
func NewSignerFromPEM(privateKeyPEM string) (*Signer, error) {
	block, err := decodePEM(privateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("ticketjwt: failed to decode private key PEM: %w", err)
	}

	var privateKey *rsa.PrivateKey

	switch block.Type {
	case "RSA PRIVATE KEY":
		privateKey, err = x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("ticketjwt: failed to parse PKCS1 private key: %w", err)
		}
	case "PRIVATE KEY":
		key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("ticketjwt: failed to parse PKCS8 private key: %w", err)
		}
		var ok bool
		privateKey, ok = key.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("ticketjwt: PEM key is not an RSA private key")
		}
	default:
		return nil, fmt.Errorf("ticketjwt: unsupported PEM block type: %s", block.Type)
	}

	return &Signer{privateKey: privateKey}, nil
}

// NewVerifierFromPEM creates a Verifier from a PEM-encoded RSA public key.
func NewVerifierFromPEM(publicKeyPEM string) (*Verifier, error) {
	block, err := decodePEM(publicKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("ticketjwt: failed to decode public key PEM: %w", err)
	}

	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("ticketjwt: failed to parse public key: %w", err)
	}

	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("ticketjwt: PEM key is not an RSA public key")
	}

	return &Verifier{publicKey: rsaPub}, nil
}

// NewVerifierFromSigner extracts a Verifier from a Signer.
// Useful in tests and local development where both keys are available.
func NewVerifierFromSigner(s *Signer) *Verifier {
	return &Verifier{publicKey: &s.privateKey.PublicKey}
}

// Sign creates a signed RS256 JWT for a ticket QR code.
// Tickets do not expire — validity is controlled by the ticket status in the DB.
func (s *Signer) Sign(ticketID, eventID uuid.UUID, serialNumber string, orderLineID uuid.UUID) (string, error) {
	claims := &Claims{
		TicketID:     ticketID.String(),
		EventID:      eventID.String(),
		SerialNumber: serialNumber,
		OrderLineID:  orderLineID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt: jwt.NewNumericDate(time.Now()),
			Issuer:   "uduxpass-tickets",
			Subject:  ticketID.String(),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signed, err := token.SignedString(s.privateKey)
	if err != nil {
		return "", fmt.Errorf("ticketjwt: failed to sign ticket JWT: %w", err)
	}

	return signed, nil
}

// Verify parses and validates a ticket QR code JWT using the RSA public key.
// Returns the claims on success. Rejects tokens with wrong algorithm (alg confusion attack).
func (v *Verifier) Verify(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		// Enforce RS256 — reject HS256 / none / any other method
		if token.Method.Alg() != jwt.SigningMethodRS256.Alg() {
			return nil, fmt.Errorf("ticketjwt: unexpected signing method: %v", token.Header["alg"])
		}
		return v.publicKey, nil
	})

	if err != nil {
		return nil, fmt.Errorf("ticketjwt: token verification failed: %w", err)
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("ticketjwt: invalid token claims")
	}

	if claims.TicketID == "" || claims.EventID == "" {
		return nil, errors.New("ticketjwt: token missing required claims (tid, eid)")
	}
	if claims.Issuer != "uduxpass-tickets" {
		return nil, errors.New("ticketjwt: unexpected issuer")
	}
	if claims.Subject != claims.TicketID {
		return nil, errors.New("ticketjwt: subject does not match ticket identity")
	}

	return claims, nil
}

// PublicKeyPEM returns the PEM-encoded RSA public key from a Signer.
// Use this to distribute the public key to scanner apps.
func (s *Signer) PublicKeyPEM() (string, error) {
	return marshalPublicKeyPEM(&s.privateKey.PublicKey)
}

// PublicKeyPEM returns the PEM-encoded RSA public key held by the Verifier.
// Scanner apps fetch this to verify ticket QR JWT signatures offline. It is safe to
// distribute — it is the public half and cannot sign tickets.
func (v *Verifier) PublicKeyPEM() (string, error) {
	if v == nil || v.publicKey == nil {
		return "", errors.New("ticketjwt: verifier has no public key")
	}
	return marshalPublicKeyPEM(v.publicKey)
}

func marshalPublicKeyPEM(pub *rsa.PublicKey) (string, error) {
	pubBytes, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", fmt.Errorf("ticketjwt: failed to marshal public key: %w", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubBytes})), nil
}

// GenerateKeyPair generates a new RSA-2048 key pair and returns both as PEM strings.
// Use this ONCE at setup to generate keys; store them securely in your secrets manager.
func GenerateKeyPair() (privateKeyPEM, publicKeyPEM string, err error) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", fmt.Errorf("ticketjwt: failed to generate RSA key pair: %w", err)
	}

	// Encode private key
	privateBytes := x509.MarshalPKCS1PrivateKey(privateKey)
	privatePEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: privateBytes,
	})

	// Encode public key
	publicBytes, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		return "", "", fmt.Errorf("ticketjwt: failed to marshal public key: %w", err)
	}
	publicPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: publicBytes,
	})

	return string(privatePEM), string(publicPEM), nil
}

// LoadFromEnv accepts either an inline PEM or a mounted secret file. File-based
// keys are preferred in CI and production because process environments and step
// diagnostics can expose multiline values.
func loadPEMSecret(valueEnv, fileEnv string) (string, error) {
	if value := strings.TrimSpace(os.Getenv(valueEnv)); value != "" {
		return value, nil
	}
	path := strings.TrimSpace(os.Getenv(fileEnv))
	if path == "" {
		return "", fmt.Errorf("ticketjwt: configure %s or %s", valueEnv, fileEnv)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("ticketjwt: read %s: %w", fileEnv, err)
	}
	if len(contents) == 0 {
		return "", fmt.Errorf("ticketjwt: %s points to an empty file", fileEnv)
	}
	return string(contents), nil
}

func LoadSignerFromEnv() (*Signer, error) {
	pemStr, err := loadPEMSecret("TICKET_JWT_PRIVATE_KEY_PEM", "TICKET_JWT_PRIVATE_KEY_FILE")
	if err != nil {
		return nil, err
	}
	return NewSignerFromPEM(pemStr)
}

func LoadVerifierFromEnv() (*Verifier, error) {
	pemStr, err := loadPEMSecret("TICKET_JWT_PUBLIC_KEY_PEM", "TICKET_JWT_PUBLIC_KEY_FILE")
	if err != nil {
		return nil, err
	}
	return NewVerifierFromPEM(pemStr)
}

// decodePEM handles both real newlines and literal \n escape sequences,
// which is common when PEM keys are stored in environment variables.
func decodePEM(pemStr string) (*pem.Block, error) {
	// Replace literal \n with actual newlines (env var encoding)
	normalized := strings.ReplaceAll(pemStr, `\n`, "\n")

	block, _ := pem.Decode([]byte(normalized))
	if block == nil {
		return nil, errors.New("failed to decode PEM block — check key format")
	}

	return block, nil
}
