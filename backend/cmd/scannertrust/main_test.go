package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"testing"
)

func TestDeriveTrustRootsMatchesProductionSignatureAuthorities(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaPrivate, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(&rsaPrivate.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	ticketPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: spki})
	expectedFingerprint := sha256.Sum256(spki)
	encodedSeed := base64.StdEncoding.EncodeToString(private.Seed())
	gotKey, gotDigest, err := deriveTrustRoots(encodedSeed, ticketPEM)
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != base64.StdEncoding.EncodeToString(public) ||
		gotDigest != hex.EncodeToString(expectedFingerprint[:]) {
		t.Fatal("published trust roots do not match the backend signing identities")
	}
	if _, _, err := deriveTrustRoots(base64.StdEncoding.EncodeToString([]byte("too short")), ticketPEM); err == nil {
		t.Fatal("truncated Ed25519 seed accepted")
	}
	if _, _, err := deriveTrustRoots(encodedSeed, []byte("not a key")); err == nil {
		t.Fatal("malformed RSA trust key accepted")
	}
}
