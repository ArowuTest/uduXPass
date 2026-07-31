package main

import (
	"fmt"
	"log"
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

	jwtSecret := require("JWT_SECRET")
	if jwtSecret != "" && len(jwtSecret) < 32 {
		errors = append(errors, "JWT_SECRET must be at least 32 characters")
	}

	require("DATABASE_URL")
	privateKey := require("TICKET_JWT_PRIVATE_KEY_PEM")
	if privateKey != "" && !strings.Contains(privateKey, "BEGIN") {
		errors = append(errors, "TICKET_JWT_PRIVATE_KEY_PEM is not a PEM key")
	}
	publicKey := require("TICKET_JWT_PUBLIC_KEY_PEM")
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

	if strings.EqualFold(strings.TrimSpace(getenv("SEED_DEMO_DATA")), "true") {
		errors = append(errors, "SEED_DEMO_DATA must be false in production")
	}
	if strings.EqualFold(strings.TrimSpace(getenv("ENABLE_SCHEMA_REPAIR")), "true") {
		errors = append(errors, "ENABLE_SCHEMA_REPAIR must be false in production")
	}
	if strings.EqualFold(strings.TrimSpace(getenv("WIPE_DEMO_DATA")), "true") {
		errors = append(errors, "WIPE_DEMO_DATA must not be enabled during normal production startup")
	}

	paystackSecret := require("PAYSTACK_SECRET_KEY")
	if paystackSecret != "" && !strings.HasPrefix(paystackSecret, "sk_live_") {
		errors = append(errors, "PAYSTACK_SECRET_KEY must be a live key in production")
	}
	paystackPublic := require("PAYSTACK_PUBLIC_KEY")
	if paystackPublic != "" && !strings.HasPrefix(paystackPublic, "pk_live_") {
		errors = append(errors, "PAYSTACK_PUBLIC_KEY must be a live key in production")
	}
	if !strings.EqualFold(strings.TrimSpace(getenv("PAYSTACK_MODE")), "live") {
		errors = append(errors, "PAYSTACK_MODE must be live in production")
	}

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

	redisURL := require("REDIS_URL")
	if redisURL != "" {
		parsed, err := url.Parse(redisURL)
		if err != nil || (parsed.Scheme != "redis" && parsed.Scheme != "rediss") || parsed.Host == "" {
			errors = append(errors, "REDIS_URL must be a valid redis:// or rediss:// URL")
		}
	}

	storageProvider := strings.ToLower(strings.TrimSpace(require("STORAGE_PROVIDER")))
	switch storageProvider {
	case "gcs":
		require("GCS_BUCKET")
		if strings.TrimSpace(getenv("GCS_CREDENTIALS_JSON")) == "" && strings.TrimSpace(getenv("GCS_CREDENTIALS_FILE")) == "" {
			errors = append(errors, "GCS_CREDENTIALS_JSON or GCS_CREDENTIALS_FILE must be configured")
		}
	case "s3":
		require("S3_BUCKET")
		require("S3_REGION")
		require("S3_ACCESS_KEY_ID")
		require("S3_SECRET_ACCESS_KEY")
	case "", "local":
		errors = append(errors, "STORAGE_PROVIDER=local is not permitted in production")
	default:
		errors = append(errors, "STORAGE_PROVIDER must be gcs or s3 in production")
	}

	smsProvider := strings.ToLower(strings.TrimSpace(require("SMS_PROVIDER")))
	if smsProvider == "none" || smsProvider == "disabled" {
		errors = append(errors, "SMS_PROVIDER must select a configured provider in production")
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
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("ENV")), "production") {
		return
	}
	if errors := productionConfigErrors(os.Getenv); len(errors) > 0 {
		log.Fatalf("unsafe production configuration:\n - %s", strings.Join(errors, "\n - "))
	}
}
