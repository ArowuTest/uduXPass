#!/usr/bin/env python3
"""Static dangerous-pattern audit for the uduXPass Go HTTP boundary.

The scanner is deliberately conservative: it reports every registered route and
blocks request-handling patterns that bypass the repository's strict validation
contract. Semantic validation remains covered by handler/unit/E2E tests; this gate
prevents future regressions back to permissive decoding or unbounded reads.
It is not proof of route-level authorization or semantic validation coverage.
"""

from __future__ import annotations

import argparse
import dataclasses
import pathlib
import re
import sys
from collections import Counter

ROOT = pathlib.Path(__file__).resolve().parents[2]
BACKEND_ROOT = ROOT / "backend" / "internal"
HTTP_ROOT = BACKEND_ROOT / "interfaces" / "http"
SERVER_FILE = HTTP_ROOT / "server" / "server.go"


@dataclasses.dataclass(frozen=True)
class Finding:
    severity: str
    rule: str
    path: str
    line: int
    text: str


CRITICAL_RULES: tuple[tuple[str, re.Pattern[str], str], ...] = (
    (
        "permissive-json-binding",
        re.compile(r"\.(?:ShouldBindJSON|BindJSON|MustBindWith)\s*\("),
        "Use handlers.BindStrictJSON/bindStrictJSON so bodies are bounded, single-value and reject unknown fields.",
    ),
    (
        "ignored-decode-error",
        re.compile(r"_\s*=\s*(?:handlers\.)?(?:BindStrictJSON|bindStrictJSON)\s*\("),
        "Never ignore a strict JSON decode error.",
    ),
    (
        "unbounded-request-read",
        re.compile(r"io\.ReadAll\s*\(\s*c\.Request\.Body\s*\)"),
        "Wrap the body with http.MaxBytesReader or use a bounded helper before reading.",
    ),
    (
        "unchecked-pagination-parse",
        re.compile(r"\b(?:page|limit|offset)\s*,\s*_\s*:=\s*strconv\.Atoi\s*\("),
        "Malformed pagination must return 400 rather than silently becoming zero/default.",
    ),
    (
        "prefix-integer-parser",
        re.compile(r"fmt\.Sscanf\s*\([^\n]*%d"),
        "fmt.Sscanf accepts numeric prefixes such as '10junk'; use strconv.Atoi with bounds.",
    ),
)

SERVER_OWNED_REQUIRED_RE = re.compile(
    r'`(?=[^`]*json:"-")(?=[^`]*(?:binding|validate):"[^"]*\brequired\b)[^`]*`'
)

REVIEWED_WARNING_EXCEPTIONS: dict[tuple[str, str], str] = {
    ("multipart-form-file", "backend/internal/interfaces/http/handlers/upload_handler.go"): "Multipart parsing is preceded by MaxBytesReader and storage-layer MIME/content validation.",
    ("query-parser", "backend/internal/interfaces/http/middleware/admin_sensitive_read_audit.go"): "This middleware records bounded query-key names for audit evidence; it does not interpret endpoint input.",
    ("raw-json-unmarshal", "backend/internal/interfaces/http/server/jwt_rotation_config.go"): "This parses a bounded process environment variable at startup, not an HTTP request.",
}


WARNING_RULES: tuple[tuple[str, re.Pattern[str], str], ...] = (
    (
        "raw-json-unmarshal",
        re.compile(r"json\.Unmarshal\s*\("),
        "Confirm the input was bounded and that exactly one JSON value/object is accepted.",
    ),
    (
        "multipart-form-file",
        re.compile(r"\.FormFile\s*\("),
        "Confirm MaxBytesReader is applied before multipart parsing and content is sniffed server-side.",
    ),
    (
        "query-parser",
        re.compile(r"\.(?:Query|DefaultQuery)\s*\("),
        "Confirm length, enum/date and numeric bounds are enforced for this query value.",
    ),
)

ROUTE_RE = re.compile(
    r"\b(?P<group>[A-Za-z_][A-Za-z0-9_]*)\.(?P<method>GET|POST|PUT|PATCH|DELETE)\s*\(\s*\"(?P<path>[^\"]+)\"",
    re.MULTILINE,
)


def relative(path: pathlib.Path) -> str:
    return path.relative_to(ROOT).as_posix()


def iter_http_go_files() -> list[pathlib.Path]:
    return sorted(path for path in HTTP_ROOT.rglob("*.go") if not path.name.endswith("_test.go"))


def iter_backend_go_files() -> list[pathlib.Path]:
    return sorted(path for path in BACKEND_ROOT.rglob("*.go") if not path.name.endswith("_test.go"))


def scan_patterns() -> list[Finding]:
    findings: list[Finding] = []
    for path in iter_http_go_files():
        lines = path.read_text(encoding="utf-8").splitlines()
        for number, line in enumerate(lines, start=1):
            for rule, pattern, advice in CRITICAL_RULES:
                if pattern.search(line):
                    findings.append(Finding("critical", rule, relative(path), number, f"{line.strip()} — {advice}"))
            for rule, pattern, advice in WARNING_RULES:
                if pattern.search(line):
                    rel = relative(path)
                    reviewed = REVIEWED_WARNING_EXCEPTIONS.get((rule, rel))
                    if reviewed:
                        findings.append(Finding("reviewed", rule, rel, number, f"{line.strip()} — {reviewed}"))
                    else:
                        findings.append(Finding("warning", rule, rel, number, f"{line.strip()} — {advice}"))

    # Server-owned fields are assigned from authentication, path parameters or
    # trusted middleware after JSON binding. Marking json:"-" fields as required
    # makes every legitimate client request fail before that assignment occurs.
    for path in iter_backend_go_files():
        lines = path.read_text(encoding="utf-8").splitlines()
        for number, line in enumerate(lines, start=1):
            if SERVER_OWNED_REQUIRED_RE.search(line):
                findings.append(
                    Finding(
                        "critical",
                        "server-owned-required-field",
                        relative(path),
                        number,
                        f"{line.strip()} — Validate server-owned identity in the handler/service after trusted assignment, not in client JSON binding.",
                    )
                )
    return findings


def routes() -> list[tuple[str, str, str, int]]:
    text = SERVER_FILE.read_text(encoding="utf-8")
    result: list[tuple[str, str, str, int]] = []
    for match in ROUTE_RE.finditer(text):
        line = text.count("\n", 0, match.start()) + 1
        result.append((match.group("method"), match.group("path"), match.group("group"), line))
    return result


def render_report(findings: list[Finding], route_rows: list[tuple[str, str, str, int]]) -> str:
    counts = Counter(f.severity for f in findings)
    method_counts = Counter(method for method, _, _, _ in route_rows)
    out: list[str] = [
        "# Endpoint dangerous-pattern audit",
        "",
        "> Scope: this lexical regression gate inventories routes and blocks known unsafe parsing patterns. "
        "It does not prove route-level authorization, ownership checks, or complete semantic validation.",
        "",
        f"Registered route declarations found: **{len(route_rows)}**",
        f"Critical findings: **{counts['critical']}**",
        f"Review warnings: **{counts['warning']}**",
        f"Reviewed safe exceptions: **{counts['reviewed']}**",
        "",
        "## Route inventory",
        "",
        "| Method | Path fragment | Route group | server.go line |",
        "|---|---|---|---:|",
    ]
    for method, path, group, line in route_rows:
        out.append(f"| `{method}` | `{path}` | `{group}` | {line} |")
    out.extend(["", "Route declarations by method: " + ", ".join(f"{m}={method_counts[m]}" for m in sorted(method_counts)), ""])

    for severity in ("critical", "warning", "reviewed"):
        selected = [f for f in findings if f.severity == severity]
        out.extend([f"## {severity.title()} findings", ""])
        if not selected:
            out.append("None.")
        else:
            out.extend(["| Rule | Location | Evidence |", "|---|---|---|"])
            for finding in selected:
                evidence = finding.text.replace("|", "\\|").replace("`", "'")
                out.append(f"| `{finding.rule}` | `{finding.path}:{finding.line}` | {evidence} |")
        out.append("")
    return "\n".join(out) + "\n"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--report", default="endpoint-validation-report.md")
    parser.add_argument("--no-fail", action="store_true", help="Generate findings without failing on critical rules")
    args = parser.parse_args()

    if not SERVER_FILE.exists():
        raise SystemExit(f"server route file not found: {SERVER_FILE}")

    findings = scan_patterns()
    route_rows = routes()
    report = render_report(findings, route_rows)
    report_path = ROOT / args.report
    report_path.write_text(report, encoding="utf-8")
    print(report)

    critical = sum(1 for finding in findings if finding.severity == "critical")
    if critical and not args.no_fail:
        print(f"endpoint validation audit failed with {critical} critical finding(s)", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
