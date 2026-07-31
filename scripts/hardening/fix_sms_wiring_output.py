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
    '''\tfrontendURL := getEnv("FRONTEND_URL", "http://localhost:3000")\n\tbaseURL := getEnv("BASE_URL", "http://localhost:8080")''',
    '''\tapiBaseURL := getEnv("BASE_URL", "http://localhost:8080")''',
)
replace_once(
    server,
    '''\t\tCallbackURL:     getEnv("MOMO_CALLBACK_URL", strings.TrimRight(baseURL, "/")+"/v1/webhooks/momo"),''',
    '''\t\tCallbackURL:     getEnv("MOMO_CALLBACK_URL", strings.TrimRight(apiBaseURL, "/")+"/v1/webhooks/momo"),''',
)
replace_once(
    server,
    '''\t// Complimentary (free) ticket allocation for partner events (e.g. MTN).\n\t// Reuses the RS256 ticket signer so comp tickets scan identically to paid ones.\n\t// SMS notifier is nil for now (logs instead); shares the auth phone normaliser.''',
    '''\t// Complimentary ticket notifications use the same provider-neutral sender\n\t// selected for OTPs. Ticket issuance remains committed even if notification fails.''',
)
replace_once(
    server,
    '''\t\tticketSigner,\n\t\tnil,\n\t\tauth.NormalizePhone,''',
    '''\t\tticketSigner,\n\t\tsmsSender,\n\t\tauth.NormalizePhone,''',
)

guard = "backend/cmd/production_guard.go"
old_guard = '''\tsmsProvider := strings.ToLower(strings.TrimSpace(require("SMS_PROVIDER")))
\tswitch smsProvider {
\tcase "termii":
\t\trequireHTTPS("TERMII_BASE_URL")
\t\trequire("TERMII_API_KEY")
\t\tsenderID := require("TERMII_SENDER_ID")
\t\tif senderID != "" && (len(senderID) < 3 || len(senderID) > 11) {
\t\t\terrors = append(errors, "TERMII_SENDER_ID must contain 3 to 11 characters")
\t\t}
\tcase "", "none", "disabled":
\t\terrors = append(errors, "SMS_PROVIDER must select a configured provider in production")
\tdefault:
\t\terrors = append(errors, "SMS_PROVIDER is not supported by this build")
\t}
'''
new_guard = '''\tsmsProvider := strings.ToLower(strings.TrimSpace(require("SMS_PROVIDER")))
\tif smsProvider == "none" || smsProvider == "disabled" {
\t\terrors = append(errors, "SMS_PROVIDER must select a configured provider in production")
\t}
\t// Provider-specific validation belongs to the registered adapter factory. This
\t// keeps the generic production guard open to future adapters without coupling
\t// it to Termii or any other vendor.
'''
replace_once(guard, old_guard, new_guard)

render = "render.yaml"
replace_once(
    render,
    '''      - key: TERMII_BASE_URL\n        value: https://api.ng.termii.com''',
    '''      - key: TERMII_BASE_URL\n        sync: false''',
)

env_example = Path("backend/.env.example")
text = env_example.read_text()
text = text.replace("TERMII_BASE_URL=https://api.ng.termii.com", "TERMII_BASE_URL=")
env_example.write_text(text)
