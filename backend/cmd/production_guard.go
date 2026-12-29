package main

import (
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"sort"
	"strings"
)

// productionConfigErrors returns every unsafe or missing production setting in
// one pass. Surfacing the complete list avoids a deploy/fix/redeploy loop and,
// more importantly, prevents the service from starting in a partially secured
// state where payment callbacks, demo data or local storage are still enabled.
func productionConfigErrors(getenv func(string) string) []string {
	var errors []string

	require := func(name string) string {
		value := strings.TrimSpace(getenv(name))
		if value == "" || strings.Contains(strings.ToUpper(value), "CHANGE_ME") {
			errors = append(errors, name+" must be configured")
		}
		return value
	}
	requireHTTPS := func(name string) {
		value := require(name)
		if value == "" {
			return
		}
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			errors = append(errors, name+" must be an absolute https URL")
		}
	}

	jwtSecret := strings.TrimSpace(getenv("JWT_SECRET"))
	if jwtSecret != "" && len(jwtSecret) < 32 {
		errors = append(errors, "JWT_SECRET must be at least 32 characters when configured")
	}
	jwtDomains := map[string]string{
		"JWT_USER_SECRET":         require("JWT_USER_SECRET"),
		"JWT_ADMIN_SECRET":        require("JWT_ADMIN_SECRET"),
		"JWT_SCANNER_SECRET":      require("JWT_SCANNER_SECRET"),
		"JWT_ORGANIZER_SECRET":    require("JWT_ORGANIZER_SECRET"),
		"JWT_WAITING_ROOM_SECRET": require("JWT_WAITING_ROOM_SECRET"),
	}
	for _, prefix := range []string{"JWT_USER", "JWT_ADMIN", "JWT_SCANNER", "JWT_ORGANIZER"} {
		keyID := require(prefix + "_KEY_ID")
		if strings.ContainsAny(keyID, " \t\r\n") {
			errors = append(errors, prefix+"_KEY_ID must not contain whitespace")
		}
	}
	seenJWTSecrets := map[string]string{}
	for name, value := range jwtDomains {
		if value == "" {
			continue
		}
		if len(value) < 32 {
			errors = append(errors, name+" must be at least 32 characters")
		}
		if previous, exists := seenJWTSecrets[value]; exists {
			errors = append(errors, name+" must be different from "+previous)
		} else {
			seenJWTSecrets[value] = name
		}
	}

	runtimeDatabaseURL := require("DATABASE_URL")
	migrationDatabaseURL := require("MIGRATION_DATABASE_URL")
	if runtimeURL, runtimeErr := url.Parse(runtimeDatabaseURL); runtimeErr == nil {
		if migrationURL, migrationErr := url.Parse(migrationDatabaseURL); migrationErr == nil &&
			runtimeURL.User != nil && migrationURL.User != nil &&
			runtimeURL.User.Username() == migrationURL.User.Username() {
			errors = append(errors, "DATABASE_URL and MIGRATION_DATABASE_URL must use different database roles")
		}
	}
	privateKey := strings.TrimSpace(getenv("TICKET_JWT_PRIVATE_KEY_PEM"))
	privateKeyFile := strings.TrimSpace(getenv("TICKET_JWT_PRIVATE_KEY_FILE"))
	if privateKey == "" && privateKeyFile == "" {
		errors = append(errors, "TICKET_JWT_PRIVATE_KEY_PEM or TICKET_JWT_PRIVATE_KEY_FILE must be configured")
	}
	if privateKey != "" && !strings.Contains(privateKey, "BEGIN") {
		errors = append(errors, "TICKET_JWT_PRIVATE_KEY_PEM is not a PEM key")
	}
	publicKey := strings.TrimSpace(getenv("TICKET_JWT_PUBLIC_KEY_PEM"))
	publicKeyFile := strings.TrimSpace(getenv("TICKET_JWT_PUBLIC_KEY_FILE"))
	if publicKey == "" && publicKeyFile == "" {
		errors = append(errors, "TICKET_JWT_PUBLIC_KEY_PEM or TICKET_JWT_PUBLIC_KEY_FILE must be configured")
	}
	if publicKey != "" && !strings.Contains(publicKey, "BEGIN") {
		errors = append(errors, "TICKET_JWT_PUBLIC_KEY_PEM is not a PEM key")
	}

	cors := require("CORS_ALLOWED_ORIGINS")
	if cors != "" {
		for _, rawOrigin := range strings.Split(cors, ",") {
			origin := strings.TrimSpace(rawOrigin)
			if origin == "*" {
				errors = append(errors, "CORS_ALLOWED_ORIGINS must not contain a wildcard in production")
				continue
			}
			parsed, err := url.Parse(origin)
			if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.Path != "" {
				errors = append(errors, fmt.Sprintf("invalid production CORS origin %q", origin))
			}
		}
	}

	requireHTTPS("BASE_URL")
	requireHTTPS("FRONTEND_URL")
	requireHTTPS("SCANNER_URL")

	if isTrue(getenv("UDUXPASS_E2E_SEED")) {
		errors = append(errors, "UDUXPASS_E2E_SEED must be false in production or staging")
	}
	if isTrue(getenv("SEED_DEMO_DATA")) {
		errors = append(errors, "SEED_DEMO_DATA must be false in production or staging")
	}
	if isTrue(getenv("ENABLE_SCHEMA_REPAIR")) {
		errors = append(errors, "ENABLE_SCHEMA_REPAIR must be false in production or staging")
	}
	if isTrue(getenv("WIPE_DEMO_DATA")) {
		errors = append(errors, "WIPE_DEMO_DATA must not be enabled during normal production startup")
	}

	environment := strings.ToLower(strings.TrimSpace(getenv("ENV")))
	isProduction := environment == "production"
	paystackSecret := require("PAYSTACK_SECRET_KEY")
	if paystackSecret != "" && isProduction && !strings.HasPrefix(paystackSecret, "sk_live_") {
		errors = append(errors, "PAYSTACK_SECRET_KEY must be a live key in production")
	}
	paystackPublic := require("PAYSTACK_PUBLIC_KEY")
	if paystackPublic != "" && isProduction && !strings.HasPrefix(paystackPublic, "pk_live_") {
		errors = append(errors, "PAYSTACK_PUBLIC_KEY must be a live key in production")
	}
	if isProduction && !strings.EqualFold(strings.TrimSpace(getenv("PAYSTACK_MODE")), "live") {
		errors = append(errors, "PAYSTACK_MODE must be live in production")
	}
	if !isProduction && !strings.EqualFold(strings.TrimSpace(getenv("PAYSTACK_MODE")), "test") {
		errors = append(errors, "PAYSTACK_MODE must be test in staging")
	}

	// MoMo is a real, billable vendor integration. Requiring credentials for it
	// at boot time in staging would force that vendor decision before it's
	// actually needed — staging can run with MoMo entirely unconfigured (the
	// provider call simply fails at payment time, not at boot) and pick this
	// up later; production must have it fully wired.
	if isProduction {
		require("MOMO_API_KEY")
		require("MOMO_API_USER")
		require("MOMO_SUBSCRIPTION_KEY")
		if !strings.EqualFold(strings.TrimSpace(getenv("MOMO_ENVIRONMENT")), "production") {
			errors = append(errors, "MOMO_ENVIRONMENT must be production")
		}
		requireHTTPS("MOMO_CALLBACK_URL")
		momoWebhookSecret := require("MOMO_WEBHOOK_SECRET")
		if momoWebhookSecret != "" && len(momoWebhookSecret) < 32 {
			errors = append(errors, "MOMO_WEBHOOK_SECRET must be at least 32 characters")
		}
	} else if momoEnv := strings.TrimSpace(getenv("MOMO_ENVIRONMENT")); momoEnv != "" && !strings.EqualFold(momoEnv, "sandbox") {
		errors = append(errors, "MOMO_ENVIRONMENT must be sandbox in staging")
	}

	// Redis backs multi-instance rate limiting and the waiting room, but every
	// call site (pkg/redisclient, middleware/common.go, usecases/waitingroom)
	// is written to accept a nil client and fall back to DB-level guards or
	// single-instance in-memory state. Production must have it; staging can
	// defer provisioning it.
	redisURL := strings.TrimSpace(getenv("REDIS_URL"))
	if isProduction && redisURL == "" {
		errors = append(errors, "REDIS_URL must be configured")
	}
	if redisURL != "" {
		parsed, err := url.Parse(redisURL)
		if err != nil || (parsed.Scheme != "redis" && parsed.Scheme != "rediss") || parsed.Host == "" {
			errors = append(errors, "REDIS_URL must be a valid redis:// or rediss:// URL")
		}
	}
	trustedProxyCIDRs := require("TRUSTED_PROXY_CIDRS")
	for _, rawCIDR := range strings.Split(trustedProxyCIDRs, ",") {
		cidr := strings.TrimSpace(rawCIDR)
		if cidr == "" {
			continue
		}
		if cidr == "0.0.0.0/0" || cidr == "::/0" {
			errors = append(errors, "TRUSTED_PROXY_CIDRS must not trust the entire internet")
			continue
		}
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			errors = append(errors, "TRUSTED_PROXY_CIDRS contains an invalid CIDR")
		}
	}

	// GCS is a real GCP resource that has to be provisioned before it can be
	// used. Production must be on durable storage; staging may run on the
	// container's local disk until that resource exists, same reasoning as
	// MoMo/Redis above.
	storageProvider := strings.ToLower(strings.TrimSpace(require("STORAGE_PROVIDER")))
	switch storageProvider {
	case "gcs":
		require("GCS_BUCKET")
		if strings.TrimSpace(getenv("GCS_CREDENTIALS_JSON")) == "" && strings.TrimSpace(getenv("GCS_CREDENTIALS_FILE")) == "" {
			errors = append(errors, "GCS_CREDENTIALS_JSON or GCS_CREDENTIALS_FILE must be configured")
		}
	case "", "local":
		if isProduction {
			errors = append(errors, "STORAGE_PROVIDER=local is not permitted in production")
		}
	default:
		if isProduction {
			errors = append(errors, "STORAGE_PROVIDER must be gcs in production until another durable adapter is implemented")
		}
	}

	// The "log" SMS provider (internal/infrastructure/sms/log.go) writes OTP
	// codes to the process log stream instead of an external carrier — useful
	// for staging before a real vendor is picked, but it prints plaintext
	// codes and self-refuses to construct when ENV=production; enforce the
	// same rule here so the failure surfaces as a clean boot-time message
	// instead of a runtime construction error.
	smsProvider := strings.ToLower(strings.TrimSpace(require("SMS_PROVIDER")))
	if smsProvider == "none" || smsProvider == "disabled" {
		errors = append(errors, "SMS_PROVIDER must select a configured provider in production or staging")
	}
	if isProduction && smsProvider == "log" {
		errors = append(errors, "SMS_PROVIDER=log is not permitted in production")
	}
	// Provider-specific validation belongs to the registered adapter factory. This
	// keeps the generic production guard open to future adapters without coupling
	// it to Termii or any other vendor.

	if !strings.EqualFold(strings.TrimSpace(getenv("EMAIL_DELIVERY_DISABLED")), "true") {
		require("SMTP_HOST")
		require("SMTP_PORT")
		require("SMTP_USER")
		require("SMTP_PASSWORD")
		require("SMTP_FROM_EMAIL")
	}

	sort.Strings(errors)
	return errors
}

func init() {
	checkReleaseConfiguration()
}

func checkReleaseConfiguration() {
	environment := strings.ToLower(strings.TrimSpace(os.Getenv("ENV")))
	if environment != "production" && environment != "staging" {
		return
	}
	if errors := productionConfigErrors(os.Getenv); len(errors) > 0 {
		log.Fatalf("unsafe production configuration:\n - %s", strings.Join(errors, "\n - "))
	}
}
