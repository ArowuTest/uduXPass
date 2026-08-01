package main

import (
	"log"
	"os"
	"strings"
)

// Render is the current deployed integration environment for the Paystack test
// lifecycle, while production is gated for a separate deployment. An existing
// Render service can retain dashboard-level ENV=production even after render.yaml
// is corrected to ENV=sandbox; dashboard values take precedence and would make the
// production guard reject every intentional sandbox setting before the server boots.
//
// Correct only that narrow, internally-consistent situation: the process is
// verifiably running on Render, it advertises test-mode Paystack credentials, and
// no explicit Render-production opt-in is present. A real Render production service
// must set UDUXPASS_RENDER_PRODUCTION=YES and then satisfy the full production guard.
func isRenderSandboxDeployment(getenv func(string) string) bool {
	if getenv == nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(getenv("ENV")), "production") {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(getenv("UDUXPASS_RENDER_PRODUCTION")), "YES") {
		return false
	}

	onRender := strings.EqualFold(strings.TrimSpace(getenv("RENDER")), "true") ||
		strings.TrimSpace(getenv("RENDER_SERVICE_NAME")) != "" ||
		strings.TrimSpace(getenv("RENDER_EXTERNAL_URL")) != ""
	if !onRender {
		return false
	}

	paystackMode := strings.ToLower(strings.TrimSpace(getenv("PAYSTACK_MODE")))
	paystackSecret := strings.TrimSpace(getenv("PAYSTACK_SECRET_KEY"))
	paystackPublic := strings.TrimSpace(getenv("PAYSTACK_PUBLIC_KEY"))
	return paystackMode == "test" ||
		strings.HasPrefix(paystackSecret, "sk_test_") ||
		strings.HasPrefix(paystackPublic, "pk_test_")
}

func init() {
	if !isRenderSandboxDeployment(os.Getenv) {
		return
	}
	if err := os.Setenv("ENV", "sandbox"); err != nil {
		log.Fatalf("could not correct Render sandbox environment: %v", err)
	}
	log.Println("[startup] corrected stale Render dashboard ENV=production to sandbox for test-mode deployment")
}
