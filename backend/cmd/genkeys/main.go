// cmd/genkeys/main.go
// Generates an RSA-2048 key pair for ticket JWT signing.
// Run once during initial setup:
//
//	go run ./cmd/genkeys
//
// Copy the output into your secrets manager / .env file.
package main

import (
	"fmt"
	"os"

	"github.com/uduxpass/backend/pkg/ticketjwt"
)

func main() {
	fmt.Println("Generating RSA-2048 key pair for ticket JWT signing...")
	fmt.Println()

	privateKeyPEM, publicKeyPEM, err := ticketjwt.GenerateKeyPair()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("=== TICKET_JWT_PRIVATE_KEY_PEM (backend only — keep secret) ===")
	fmt.Println(privateKeyPEM)

	fmt.Println("=== TICKET_JWT_PUBLIC_KEY_PEM (safe to distribute to scanner) ===")
	fmt.Println(publicKeyPEM)

	fmt.Println("Store these in your secrets manager.")
	fmt.Println("Set TICKET_JWT_PRIVATE_KEY_PEM on the backend API service only.")
	fmt.Println("Set TICKET_JWT_PUBLIC_KEY_PEM on the scanner service (read-only — cannot forge).")
}
