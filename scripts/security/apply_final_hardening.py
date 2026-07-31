#!/usr/bin/env python3
from pathlib import Path
import re


def replace_once(text: str, old: str, new: str, label: str) -> str:
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{label}: expected one match, found {count}")
    return text.replace(old, new, 1)


server_path = Path("backend/internal/interfaces/http/server/server.go")
server = server_path.read_text()
pattern = re.compile(
    r'\tuserJWTSecret := principalJWTSecret\("JWT_USER_SECRET", config\.JWTSecret\).*?'
    r'\torganizerJWTService := jwt\.NewJWTServiceWithAudience\(.*?\n\t\)\n',
    re.S,
)
replacement = '''\tjwtService := principalJWTService("JWT_USER", config.JWTSecret, jwt.AudienceUser)
\tadminJWTService := principalJWTService("JWT_ADMIN", config.JWTSecret, jwt.AudienceAdmin)
\tscannerJWTService := principalJWTService("JWT_SCANNER", config.JWTSecret, jwt.AudienceScanner)
\torganizerJWTService := principalJWTService("JWT_ORGANIZER", config.JWTSecret, jwt.AudienceOrganizer)
\twaitingRoomJWTSecret := principalJWTSecret("JWT_WAITING_ROOM_SECRET", config.JWTSecret)
'''
server, count = pattern.subn(replacement, server, count=1)
if count != 1:
    raise SystemExit(f"JWT composition: expected one block, found {count}")
server_path.write_text(server)

# Require explicit key IDs in production-like environments. Previous-key maps
# are optional and parsed by the composition root; malformed JSON fails startup.
guard_path = Path("backend/cmd/production_guard.go")
guard = guard_path.read_text()
anchor = '''\tseenJWTSecrets := map[string]string{}
\tfor name, value := range jwtDomains {
'''
insert = '''\tfor _, prefix := range []string{"JWT_USER", "JWT_ADMIN", "JWT_SCANNER", "JWT_ORGANIZER"} {
\t\tkeyID := require(prefix + "_KEY_ID")
\t\tif strings.ContainsAny(keyID, " \\t\\r\\n") {
\t\t\terrors = append(errors, prefix+"_KEY_ID must not contain whitespace")
\t\t}
\t}
\tseenJWTSecrets := map[string]string{}
\tfor name, value := range jwtDomains {
'''
guard = replace_once(guard, anchor, insert, "JWT key ID production guard")
guard_path.write_text(guard)

ci_path = Path(".github/workflows/ci.yml")
ci = ci_path.read_text()
prod_audit = "npm audit --omit=dev --audit-level=high"
if ci.count(prod_audit) != 2:
    raise SystemExit(f"full dependency audit: expected two matches, found {ci.count(prod_audit)}")
ci = ci.replace(prod_audit, "npm audit --audit-level=high")

ci = replace_once(
    ci,
    '''      - name: Backend log on failure
        if: failure()
        working-directory: backend
        run: cat /tmp/uduxpass-backend.log || true
''',
    '''      - name: Scan backend runtime log for private keys
        if: always()
        working-directory: backend
        run: python3 ../scripts/security/scan_runtime_logs.py /tmp/uduxpass-backend.log

      - name: Backend log on failure
        if: failure()
        working-directory: backend
        run: cat /tmp/uduxpass-backend.log || true
''',
    "frontend runtime PEM scan",
)
ci = replace_once(
    ci,
    '''      - name: Backend log on failure
        if: failure()
        run: cat /tmp/e2e-backend.log
''',
    '''      - name: Scan backend runtime log for private keys
        if: always()
        run: python3 ../scripts/security/scan_runtime_logs.py /tmp/e2e-backend.log

      - name: Backend log on failure
        if: failure()
        run: cat /tmp/e2e-backend.log
''',
    "E2E runtime PEM scan",
)
# BuildKit emits SBOM and SLSA provenance attestations for each reviewed image.
needle = "          push: false\n          cache-from: type=gha"
if ci.count(needle) != 3:
    raise SystemExit(f"Docker attestations: expected three image builds, found {ci.count(needle)}")
ci = ci.replace(
    needle,
    "          push: false\n          sbom: true\n          provenance: mode=max\n          cache-from: type=gha",
)
ci_path.write_text(ci)
