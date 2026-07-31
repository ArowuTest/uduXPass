from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old[:100]!r}")
    file.write_text(text.replace(old, new, 1))


server = "backend/internal/interfaces/http/server/server.go"
replace_once(
    server,
    '\t"github.com/uduxpass/backend/internal/infrastructure/payments"\n\t"github.com/uduxpass/backend/internal/infrastructure/storage"',
    '\t"github.com/uduxpass/backend/internal/infrastructure/payments"\n\t"github.com/uduxpass/backend/internal/infrastructure/sms"\n\t"github.com/uduxpass/backend/internal/infrastructure/storage"',
)
replace_once(
    server,
    '''\t// Initialize use case services.\n\t// smsSender is nil until an SMS provider (Termii/vas2nets) is wired; phone\n\t// OTPs are written to the server log in the meantime (readable in Render logs).\n\t// Email service (verification codes, security alerts, ticket/order mail).\n\t// Created before authService so profile email-change codes can be delivered.\n\temailService := email.NewSMTPEmailService()\n\n\tauthService := auth.NewAuthService(''',
    '''\t// Initialize delivery services. Authentication depends only on the\n\t// sms.Sender contract; SMS_PROVIDER selects a registered adapter at composition\n\t// time. Termii is the first adapter and future providers require no auth changes.\n\temailService := email.NewSMTPEmailService()\n\tsmsSender, smsErr := sms.NewConfigured(os.Getenv)\n\tif smsErr != nil {\n\t\tpanic(fmt.Sprintf("invalid SMS provider configuration: %v", smsErr))\n\t}\n\tif config.Environment == "production" && smsSender == nil {\n\t\tpanic("SMS_PROVIDER must select a configured provider in production")\n\t}\n\n\tauthService := auth.NewAuthService(''',
)
replace_once(
    server,
    '''\t\tpasswordService,\n\t\tnil,\n\t\temailService,''',
    '''\t\tpasswordService,\n\t\tsmsSender,\n\t\temailService,''',
)
replace_once(
    server,
    '''\tfrontendURL := getEnv("FRONTEND_URL", "http://localhost:3000")\n\t_ = paystackPublicKey // stored for future use''',
    '''\tfrontendURL := getEnv("FRONTEND_URL", "http://localhost:3000")\n\tbaseURL := getEnv("BASE_URL", "http://localhost:8080")\n\t_ = paystackPublicKey // stored for future use''',
)
replace_once(
    server,
    '''\t\tCallbackURL:     getEnv("MOMO_CALLBACK_URL", frontendURL+"/api/v1/webhooks/momo"),''',
    '''\t\tCallbackURL:     getEnv("MOMO_CALLBACK_URL", strings.TrimRight(baseURL, "/")+"/v1/webhooks/momo"),''',
)

auth = "backend/internal/usecases/auth/auth_service.go"
replace_once(
    auth,
    '''// SMSSender delivers a text message to a phone number. Implementations live in\n// infrastructure (e.g. Termii, vas2nets). A nil sender falls back to logging the\n// message so OTPs can be read from the server log until an SMS provider is wired.''',
    '''// SMSSender delivers a text message to a phone number. Implementations live in\n// infrastructure and are selected at composition time. Authentication remains\n// vendor-agnostic; a nil sender means phone OTP delivery is unavailable.''',
)
replace_once(
    auth,
    '''// NewAuthService creates a new auth service. smsSender and emailService may be nil,\n// in which case OTP codes are written to the server log (read them from Render logs)\n// until real providers are configured. cfg supplies admin-managed OTP parameters.''',
    '''// NewAuthService creates a new auth service. Delivery services may be nil only in\n// environments where their flows are intentionally unavailable. OTP codes are never\n// written to application logs. cfg supplies admin-managed OTP parameters.''',
)
replace_once(
    auth,
    '''\t// Generate OTP using cryptographically secure random source (ISSUE-003 fix)\n\totp, err := s.otpService.GenerateNumericOTP(6)''',
    '''\tif s.emailService == nil {\n\t\treturn entities.NewValidationError("email", "password reset delivery is temporarily unavailable")\n\t}\n\n\t// Generate OTP using cryptographically secure random source (ISSUE-003 fix)\n\totp, err := s.otpService.GenerateNumericOTP(6)''',
)
replace_once(
    auth,
    '''\t// TODO: Wire real email/SMS delivery here\n\t// In production: call emailService.SendOTP() or smsService.SendOTP()\n\t// NEVER log the OTP to stdout (ISSUE-018 fix)\n\t_ = otp // persisted in DB; delivery implementation per environment\n\n\treturn nil''',
    '''\tif sendErr := s.emailService.SendVerificationCode(ctx, email, otp, "password reset"); sendErr != nil {\n\t\totpToken.Status = entities.OTPStatusExpired\n\t\t_ = s.otpRepo.Update(ctx, otpToken)\n\t\treturn fmt.Errorf("password reset delivery failed: %w", sendErr)\n\t}\n\n\treturn nil''',
)
replace_once(
    auth,
    '''\tphone := NormalizePhone(rawPhone)\n\tif len(phone) < 10 {\n\t\treturn entities.NewValidationError("phone", "a valid mobile number is required")\n\t}\n\n\totpLength, otpExpiry, otpMaxAttempts, reqPer10min := s.otpParams(ctx)''',
    '''\tphone := NormalizePhone(rawPhone)\n\tif len(phone) < 10 {\n\t\treturn entities.NewValidationError("phone", "a valid mobile number is required")\n\t}\n\tif s.smsSender == nil {\n\t\treturn entities.NewValidationError("phone", "SMS verification is temporarily unavailable")\n\t}\n\n\totpLength, otpExpiry, otpMaxAttempts, reqPer10min := s.otpParams(ctx)''',
)
replace_once(
    auth,
    '''\tmessage := fmt.Sprintf("Your uduXPass verification code is %s. It expires in %d minutes.", code, int(otpExpiry.Minutes()))\n\tdelivered := false\n\tif s.smsSender != nil {\n\t\tif sendErr := s.smsSender.Send(ctx, phone, message); sendErr != nil {\n\t\t\tlog.Printf("warn: SMS delivery failed phone=%s err=%v", phone, sendErr)\n\t\t} else {\n\t\t\tdelivered = true\n\t\t}\n\t}\n\tif !delivered {\n\t\t// Temporary fallback until an SMS provider is integrated: surface the OTP\n\t\t// in the server log so it can be read from Render logs. Remove once SMS is live.\n\t\tlog.Printf("[OTP-FALLBACK] phone=%s code=%s purpose=login (no SMS provider configured)", phone, code)\n\t}\n\n\treturn nil''',
    '''\tmessage := fmt.Sprintf("Your uduXPass verification code is %s. It expires in %d minutes.", code, int(otpExpiry.Minutes()))\n\tif sendErr := s.smsSender.Send(ctx, phone, message); sendErr != nil {\n\t\totpToken.Status = entities.OTPStatusExpired\n\t\t_ = s.otpRepo.Update(ctx, otpToken)\n\t\treturn fmt.Errorf("SMS verification delivery failed: %w", sendErr)\n\t}\n\n\treturn nil''',
)
replace_once(
    auth,
    '''// address. Codes fall back to the server log when no mail provider is configured.''',
    '''// address. Delivery failure expires the code and returns an error; codes are never logged.''',
)
replace_once(
    auth,
    '''\tif s.emailService != nil {\n\t\tif sendErr := s.emailService.SendVerificationCode(ctx, email, code, "email change"); sendErr != nil {\n\t\t\tlog.Printf("warn: email code delivery failed to=%s err=%v", email, sendErr)\n\t\t\tlog.Printf("[EMAIL-OTP-FALLBACK] to=%s code=%s purpose=email_change (delivery error)", email, code)\n\t\t}\n\t} else {\n\t\tlog.Printf("[EMAIL-OTP-FALLBACK] to=%s code=%s purpose=email_change (no email service)", email, code)\n\t}\n\treturn nil''',
    '''\tif s.emailService == nil {\n\t\ttoken.Status = entities.OTPStatusExpired\n\t\t_ = s.otpRepo.Update(ctx, token)\n\t\treturn entities.NewValidationError("email", "email verification is temporarily unavailable")\n\t}\n\tif sendErr := s.emailService.SendVerificationCode(ctx, email, code, "email change"); sendErr != nil {\n\t\ttoken.Status = entities.OTPStatusExpired\n\t\t_ = s.otpRepo.Update(ctx, token)\n\t\treturn fmt.Errorf("email verification delivery failed: %w", sendErr)\n\t}\n\treturn nil''',
)
replace_once(
    auth,
    '''// ConfirmPhoneChange — closing the previous hole where PUT /user/profile overwrote the\n// login phone with no verification. Codes fall back to the server log without SMS.''',
    '''// ConfirmPhoneChange — closing the previous hole where PUT /user/profile overwrote the\n// login phone with no verification. Delivery failures expire the code and return an error.''',
)
replace_once(
    auth,
    '''\tphone := NormalizePhone(rawPhone)\n\tif phone == "" {\n\t\treturn entities.NewValidationError("phone", "enter a valid phone number")\n\t}\n\tuser, err := s.userRepo.GetByID(ctx, userID)''',
    '''\tphone := NormalizePhone(rawPhone)\n\tif phone == "" {\n\t\treturn entities.NewValidationError("phone", "enter a valid phone number")\n\t}\n\tif s.smsSender == nil {\n\t\treturn entities.NewValidationError("phone", "SMS verification is temporarily unavailable")\n\t}\n\tuser, err := s.userRepo.GetByID(ctx, userID)''',
)
replace_once(
    auth,
    '''\tmessage := fmt.Sprintf("Your uduXPass phone-change code is %s. It expires in %d minutes.", code, int(expiry.Minutes()))\n\tdelivered := false\n\tif s.smsSender != nil {\n\t\tif sendErr := s.smsSender.Send(ctx, phone, message); sendErr != nil {\n\t\t\tlog.Printf("warn: SMS delivery failed phone=%s err=%v", phone, sendErr)\n\t\t} else {\n\t\t\tdelivered = true\n\t\t}\n\t}\n\tif !delivered {\n\t\tlog.Printf("[OTP-FALLBACK] phone=%s code=%s purpose=phone_change (no SMS provider configured)", phone, code)\n\t}\n\treturn nil''',
    '''\tmessage := fmt.Sprintf("Your uduXPass phone-change code is %s. It expires in %d minutes.", code, int(expiry.Minutes()))\n\tif sendErr := s.smsSender.Send(ctx, phone, message); sendErr != nil {\n\t\ttoken.Status = entities.OTPStatusExpired\n\t\t_ = s.otpRepo.Update(ctx, token)\n\t\treturn fmt.Errorf("phone verification delivery failed: %w", sendErr)\n\t}\n\treturn nil''',
)

guard = "backend/cmd/production_guard.go"
replace_once(
    guard,
    '''\tif !strings.EqualFold(strings.TrimSpace(getenv("EMAIL_DELIVERY_DISABLED")), "true") {''',
    '''\tsmsProvider := strings.ToLower(strings.TrimSpace(require("SMS_PROVIDER")))\n\tswitch smsProvider {\n\tcase "termii":\n\t\trequireHTTPS("TERMII_BASE_URL")\n\t\trequire("TERMII_API_KEY")\n\t\tsenderID := require("TERMII_SENDER_ID")\n\t\tif senderID != "" && (len(senderID) < 3 || len(senderID) > 11) {\n\t\t\terrors = append(errors, "TERMII_SENDER_ID must contain 3 to 11 characters")\n\t\t}\n\tcase "", "none", "disabled":\n\t\terrors = append(errors, "SMS_PROVIDER must select a configured provider in production")\n\tdefault:\n\t\terrors = append(errors, "SMS_PROVIDER is not supported by this build")\n\t}\n\n\tif !strings.EqualFold(strings.TrimSpace(getenv("EMAIL_DELIVERY_DISABLED")), "true") {''',
)

guard_test = "backend/cmd/production_guard_test.go"
replace_once(
    guard_test,
    '''\t\t"EMAIL_DELIVERY_DISABLED": "false",''',
    '''\t\t"SMS_PROVIDER":            "termii",\n\t\t"TERMII_BASE_URL":         "https://api.ng.termii.com",\n\t\t"TERMII_API_KEY":          "termii-key",\n\t\t"TERMII_SENDER_ID":        "uduXPass",\n\t\t"EMAIL_DELIVERY_DISABLED": "false",''',
)
replace_once(
    guard_test,
    '''\tvalues["CORS_ALLOWED_ORIGINS"] = "*"''',
    '''\tvalues["CORS_ALLOWED_ORIGINS"] = "*"\n\tvalues["SMS_PROVIDER"] = "disabled"''',
)
replace_once(
    guard_test,
    '''\t\t"CORS_ALLOWED_ORIGINS must not contain a wildcard",''',
    '''\t\t"CORS_ALLOWED_ORIGINS must not contain a wildcard",\n\t\t"SMS_PROVIDER must select a configured provider",''',
)

render = "render.yaml"
replace_once(
    render,
    '''      # Transactional email.\n      - key: SMTP_HOST''',
    '''      # Transactional SMS. SMS_PROVIDER selects a registered adapter;\n      # adding another provider does not change authentication use cases.\n      - key: SMS_PROVIDER\n        value: termii\n      - key: TERMII_BASE_URL\n        value: https://api.ng.termii.com\n      - key: TERMII_API_KEY\n        sync: false\n      - key: TERMII_SENDER_ID\n        value: uduXPass\n\n      # Transactional email.\n      - key: SMTP_HOST''',
)

env_example = Path("backend/.env.example")
text = env_example.read_text()
if "SMS_PROVIDER=" not in text:
    marker = "# Email configuration"
    block = '''# SMS provider (pluggable; Termii is the first adapter)\nSMS_PROVIDER=termii\nTERMII_BASE_URL=https://api.ng.termii.com\nTERMII_API_KEY=\nTERMII_SENDER_ID=uduXPass\n\n'''
    text = text.replace(marker, block + marker, 1) if marker in text else text + "\n" + block
    env_example.write_text(text)
