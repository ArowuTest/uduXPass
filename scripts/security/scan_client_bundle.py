#!/usr/bin/env python3
"""Fail CI when a server credential is embedded in a browser build.

The scanner reports only the file and rule name, never the matched value. It is
intentionally narrow: public browser configuration such as NEXT_PUBLIC_API_URL,
VITE_API_BASE_URL and publishable payment keys are not secrets by themselves.
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

RULES: tuple[tuple[str, re.Pattern[bytes]], ...] = (
    ("private key", re.compile(rb"-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----")),
    ("Paystack/Stripe secret key", re.compile(rb"\bsk_(?:live|test)_[A-Za-z0-9]{16,}\b")),
    ("OpenAI-style secret key", re.compile(rb"\bsk-[A-Za-z0-9_-]{20,}\b")),
    ("Slack token", re.compile(rb"\bxox[baprs]-[A-Za-z0-9-]{20,}\b")),
    ("AWS access key", re.compile(rb"\b(?:AKIA|ASIA)[A-Z0-9]{16}\b")),
    ("database URL with credentials", re.compile(rb"\bpostgres(?:ql)?://[^\s:/]+:[^\s@]+@[^\s]+", re.IGNORECASE)),
    ("service-role credential", re.compile(rb"\bservice[_-]?role[_-]?(?:key|secret)\b\s*[:=]\s*[\"']?[A-Za-z0-9._-]{20,}", re.IGNORECASE)),
    ("JWT signing secret literal", re.compile(rb"\bJWT_SECRET\b\s*[:=]\s*[\"'][^\"']{32,}[\"']", re.IGNORECASE)),
    ("SMTP password literal", re.compile(rb"\bSMTP_PASSWORD\b\s*[:=]\s*[\"'][^\"']{12,}[\"']", re.IGNORECASE)),
)

TEXT_SUFFIXES = {
    ".js", ".mjs", ".cjs", ".json", ".html", ".css", ".map", ".txt", ".xml",
}


def iter_files(root: Path):
    if not root.exists():
        raise FileNotFoundError(f"bundle path does not exist: {root}")
    for path in root.rglob("*"):
        if not path.is_file() or path.suffix.lower() not in TEXT_SUFFIXES:
            continue
        # Source maps can be large, but they are exactly where an inlined build-time
        # secret may survive, so scan them with the same bounded read protection.
        if path.stat().st_size > 100 * 1024 * 1024:
            raise RuntimeError(f"refusing to scan unexpectedly large bundle file: {path}")
        yield path


def scan(root: Path) -> list[tuple[Path, str]]:
    findings: list[tuple[Path, str]] = []
    for path in iter_files(root):
        data = path.read_bytes()
        for rule_name, pattern in RULES:
            if pattern.search(data):
                findings.append((path, rule_name))
    return findings


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("paths", nargs="+", type=Path)
    args = parser.parse_args()

    findings: list[tuple[Path, str]] = []
    try:
        for root in args.paths:
            findings.extend(scan(root))
    except (OSError, RuntimeError) as exc:
        print(f"bundle secret scan failed safely: {exc}", file=sys.stderr)
        return 2

    if findings:
        print("Potential server credentials were found in a client bundle.", file=sys.stderr)
        print("Matched values are intentionally redacted. Rotate any confirmed exposure.", file=sys.stderr)
        for path, rule in sorted(set(findings), key=lambda item: (str(item[0]), item[1])):
            print(f" - {path}: {rule}", file=sys.stderr)
        return 1

    print("Client bundle secret scan passed.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
