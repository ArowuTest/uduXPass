// scannertrust prints PUBLIC release trust anchors for the Scanner PWA.
// It reads the existing backend-only Ed25519 signing seed and the current
// RS256 ticket PUBLIC key; it never emits private material.
package main

import (
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
)

func deriveTrustRoots(seedEncoded string, ticketPEM []byte) (string, string, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(seedEncoded))
	if err != nil || len(seed) != ed25519.SeedSize {
		return "", "", fmt.Errorf("SCANNER_OFFLINE_ED25519_SEED_B64 must decode to exactly 32 bytes")
	}
	block, _ := pem.Decode(ticketPEM)
	if block == nil || block.Type != "PUBLIC KEY" {
		return "", "", fmt.Errorf("ticket RS256 PUBLIC KEY PEM is missing or malformed")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return "", "", fmt.Errorf("ticket key is not valid SPKI: %w", err)
	}
	rsaKey, ok := parsed.(*rsa.PublicKey)
	if !ok || rsaKey.N.BitLen() < 2048 {
		return "", "", fmt.Errorf("ticket trust anchor must be an RSA public key of at least 2048 bits")
	}
	public := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	digest := sha256.Sum256(block.Bytes)
	return base64.StdEncoding.EncodeToString(public), hex.EncodeToString(digest[:]), nil
}

func main() {
	ticketPEM := []byte(os.Getenv("TICKET_JWT_PUBLIC_KEY_PEM"))
	if len(strings.TrimSpace(string(ticketPEM))) == 0 {
		file := strings.TrimSpace(os.Getenv("TICKET_JWT_PUBLIC_KEY_FILE"))
		if file != "" {
			var err error
			ticketPEM, err = os.ReadFile(file)
			if err != nil {
				fmt.Fprintln(os.Stderr, "read ticket public-key file:", err)
				os.Exit(1)
			}
		}
	}
	leaseKey, ticketDigest, err := deriveTrustRoots(
		os.Getenv("SCANNER_OFFLINE_ED25519_SEED_B64"), ticketPEM)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// Only public key or public-key digest are printed.
	fmt.Println("VITE_SCANNER_OFFLINE_ED25519_PUBLIC_KEY_B64=" + leaseKey)
	fmt.Println("VITE_SCANNER_TICKET_RS256_SPKI_SHA256=" + ticketDigest)
}
