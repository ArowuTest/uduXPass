package main

import (
	"strings"
	"testing"
)

func validProductionEnvironment() map[string]string {
	privatePEM := "-----" + "BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----"
	publicPEM := "-----" + "BEGIN PUBLIC KEY-----\nabc\n-----END PUBLIC KEY-----"
	return map[string]string{
		"ENV":                        "production",
		"JWT_SECRET":                 strings.Repeat("z", 64),
		"JWT_USER_SECRET":            strings.Repeat("a", 64),
		"JWT_USER_KEY_ID":            "user-2026-07",
		"JWT_ADMIN_SECRET":           strings.Repeat("b", 64),
		"JWT_ADMIN_KEY_ID":           "admin-2026-07",
		"JWT_SCANNER_SECRET":         strings.Repeat("c", 64),
		"JWT_SCANNER_KEY_ID":         "scanner-2026-07",
		"JWT_ORGANIZER_SECRET":       strings.Repeat("d", 64),
		"JWT_ORGANIZER_KEY_ID":       "organizer-2026-07",
		"JWT_WAITING_ROOM_SECRET":    strings.Repeat("e", 64),
		"DATABASE_URL":               "postgres://user:password@db.internal:5432/uduxpass?sslmode=require",
		"MIGRATION_DATABASE_URL":     "postgres://migration_owner:password@db.internal:5432/uduxpass?sslmode=require",
		"TICKET_JWT_PRIVATE_KEY_PEM": privatePEM,
		"TICKET_JWT_PUBLIC_KEY_PEM":  publicPEM,
		"CORS_ALLOWED_ORIGINS":       "https://uduxpass.com,https://admin.uduxpass.com,https://scanner.uduxpass.com",
		"BASE_URL":                   "https://api.uduxpass.com",
		"FRONTEND_URL":               "https://uduxpass.com",
		"SCANNER_URL":                "https://scanner.uduxpass.com",
		"SEED_DEMO_DATA":             "false",
		"ENABLE_SCHEMA_REPAIR":       "false",
		"WIPE_DEMO_DATA":             "false",
		"PAYSTACK_SECRET_KEY":        "sk_live_example",
		"PAYSTACK_PUBLIC_KEY":        "pk_live_example",
		"PAYSTACK_MODE":              "live",
		"MOMO_API_KEY":               "momo-key",
		"MOMO_API_USER":              "momo-user",
		"MOMO_SUBSCRIPTION_KEY":      "momo-subscription",
		"MOMO_ENVIRONMENT":           "production",
		"MOMO_CALLBACK_URL":          "https://api.uduxpass.com/v1/webhooks/momo",
		"MOMO_WEBHOOK_SECRET":        strings.Repeat("m", 32),
		"REDIS_URL":                  "rediss://redis.internal:6380",
		"TRUSTED_PROXY_CIDRS":        "10.0.0.0/8,192.168.0.0/16",
		"STORAGE_PROVIDER":           "gcs",
		"GCS_BUCKET":                 "uduxpass-production",
		"GCS_CREDENTIALS_JSON":       `{"type":"service_account"}`,
		"SMS_PROVIDER":               "termii",
		"TERMII_BASE_URL":            "https://api.ng.termii.com",
		"TERMII_API_KEY":             "termii-key",
		"TERMII_SENDER_ID":           "uduXPass",
		"EMAIL_DELIVERY_DISABLED":    "false",
		"SMTP_HOST":                  "smtp.example.com",
		"SMTP_PORT":                  "587",
		"SMTP_USER":                  "mailer",
		"SMTP_PASSWORD":              "secret",
		"SMTP_FROM_EMAIL":            "noreply@uduxpass.com",
	}
}

func getter(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestProductionConfigAcceptsSecureConfiguration(t *testing.T) {
	t.Parallel()

	if errors := productionConfigErrors(getter(validProductionEnvironment())); len(errors) != 0 {
		t.Fatalf("expected valid production configuration, got %v", errors)
	}
}

func TestProductionConfigRejectsKnownUnsafeDefaults(t *testing.T) {
	t.Parallel()

	values := validProductionEnvironment()
	values["SEED_DEMO_DATA"] = "true"
	values["ENABLE_SCHEMA_REPAIR"] = "true"
	values["PAYSTACK_MODE"] = "test"
	values["PAYSTACK_SECRET_KEY"] = "sk_test_example"
	values["PAYSTACK_PUBLIC_KEY"] = "pk_test_example"
	values["MOMO_ENVIRONMENT"] = "sandbox"
	values["MOMO_WEBHOOK_SECRET"] = ""
	values["STORAGE_PROVIDER"] = "local"
	values["REDIS_URL"] = ""
	values["CORS_ALLOWED_ORIGINS"] = "*"
	values["SMS_PROVIDER"] = "disabled"

	errors := strings.Join(productionConfigErrors(getter(values)), "\n")
	for _, expected := range []string{
		"SEED_DEMO_DATA must be false",
		"ENABLE_SCHEMA_REPAIR must be false",
		"PAYSTACK_MODE must be live",
		"PAYSTACK_SECRET_KEY must be a live key",
		"PAYSTACK_PUBLIC_KEY must be a live key",
		"MOMO_ENVIRONMENT must be production",
		"MOMO_WEBHOOK_SECRET must be configured",
		"STORAGE_PROVIDER=local is not permitted",
		"REDIS_URL must be configured",
		"CORS_ALLOWED_ORIGINS must not contain a wildcard",
		"SMS_PROVIDER must select a configured provider",
	} {
		if !strings.Contains(errors, expected) {
			t.Errorf("expected error containing %q, got:\n%s", expected, errors)
		}
	}
}

func TestProductionConfigRequiresBackendMomoCallback(t *testing.T) {
	t.Parallel()

	values := validProductionEnvironment()
	values["MOMO_CALLBACK_URL"] = "http://localhost:3000/api/v1/webhooks/momo"
	errors := strings.Join(productionConfigErrors(getter(values)), "\n")
	if !strings.Contains(errors, "MOMO_CALLBACK_URL must be an absolute https URL") {
		t.Fatalf("expected insecure callback URL to be rejected, got %s", errors)
	}
}

func TestProductionConfigRejectsUnimplementedStorageAdapter(t *testing.T) {
	t.Parallel()

	values := validProductionEnvironment()
	values["STORAGE_PROVIDER"] = "s3"
	errors := strings.Join(productionConfigErrors(getter(values)), "\n")
	if !strings.Contains(errors, "STORAGE_PROVIDER must be gcs in production until another durable adapter is implemented") {
		t.Fatalf("expected unsupported storage adapter to be rejected, got %s", errors)
	}
}

func TestStagingConfigUsesSandboxPaymentModesButKeepsSecurityControls(t *testing.T) {
	values := validProductionEnvironment()
	values["ENV"] = "staging"
	values["PAYSTACK_MODE"] = "test"
	values["PAYSTACK_SECRET_KEY"] = "sk_test_example"
	values["PAYSTACK_PUBLIC_KEY"] = "pk_test_example"
	values["MOMO_ENVIRONMENT"] = "sandbox"
	if errors := productionConfigErrors(getter(values)); len(errors) != 0 {
		t.Fatalf("expected secure staging configuration, got %v", errors)
	}
}

func TestProductionConfigRejectsSharedPrincipalSigningSecrets(t *testing.T) {
	values := validProductionEnvironment()
	values["JWT_ADMIN_SECRET"] = values["JWT_USER_SECRET"]
	errors := strings.Join(productionConfigErrors(getter(values)), "\n")
	if !strings.Contains(errors, "JWT_ADMIN_SECRET must be different from JWT_USER_SECRET") &&
		!strings.Contains(errors, "JWT_USER_SECRET must be different from JWT_ADMIN_SECRET") {
		t.Fatalf("expected duplicate signing secret to be rejected, got %s", errors)
	}
}

func TestReleaseRejectsEveryEnabledFixtureAndMaintenanceFlag(t *testing.T) {
	for _, env := range []string{"staging", "production"} {
		for _, key := range []string{"SEED_DEMO_DATA", "UDUXPASS_E2E_SEED", "ENABLE_SCHEMA_REPAIR", "WIPE_DEMO_DATA"} {
			for _, value := range []string{"true", "1", " Yes ", "ON"} {
				values := validProductionEnvironment()
				values["ENV"] = env
				values[key] = value
				if !strings.Contains(strings.Join(productionConfigErrors(getter(values)), "\n"), key+" must") {
					t.Errorf("%s accepted %s=%q", env, key, value)
				}
			}
		}
	}
}
