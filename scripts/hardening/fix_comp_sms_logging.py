from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old[:100]!r}")
    file.write_text(text.replace(old, new, 1))


path = "backend/internal/usecases/comps/comp_service.go"
replace_once(path, '\t"fmt"\n\t"log"\n\t"strings"', '\t"fmt"\n\t"strings"')
replace_once(
    path,
    '''// SMSNotifier sends a short notification to a recipient. nil is allowed (the
// service logs instead) until an SMS provider is wired.''',
    '''// SMSNotifier sends a short notification to a recipient. The concrete provider
// is selected during composition; this service remains vendor-neutral.''',
)
replace_once(
    path,
    '''func (s *CompService) notify(ctx context.Context, phone, eventName string) {
\tmsg := fmt.Sprintf("You've been given a FREE ticket to %s on uduXPass. Log in at uduxpass with this number (%s) to view your ticket.", eventName, phone)
\tif s.sms != nil {
\t\tif err := s.sms.Send(ctx, phone, msg); err == nil {
\t\t\treturn
\t\t}
\t}
\t// Fallback until SMS is wired — visible in server/Render logs.
\tlog.Printf("[COMP-SMS-FALLBACK] phone=%s event=%q (no SMS provider configured)", phone, eventName)
}''',
    '''func (s *CompService) notify(ctx context.Context, phone, eventName string) {
\tif s.sms == nil {
\t\treturn
\t}
\tmsg := fmt.Sprintf("You've been given a FREE ticket to %s on uduXPass. Log in with this mobile number to view your ticket.", eventName)
\t// The ticket has already committed. Notification is intentionally best-effort,
\t// and failures do not log the recipient MSISDN or message content.
\t_ = s.sms.Send(ctx, phone, msg)
}''',
)
