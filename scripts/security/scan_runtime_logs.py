#!/usr/bin/env python3
"""Fail CI when runtime logs contain private-key material.

The scanner deliberately reports only file and marker names, never matching log
content, so a failed security check cannot amplify a secret into CI output.
"""

from __future__ import annotations

import argparse
import pathlib
import re
import sys

MARKERS: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("PEM private key", re.compile(r"-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----")),
    ("ticket signing private key variable", re.compile(r"TICKET_JWT_PRIVATE_KEY_(?:PEM|FILE)\s*=\s*-----BEGIN")),
    ("generic private key assignment", re.compile(r"(?i)(?:private[_-]?key|signing[_-]?key)\s*[:=]\s*['\"]?-----BEGIN")),
)


def iter_files(paths: list[pathlib.Path]) -> list[pathlib.Path]:
    files: list[pathlib.Path] = []
    for path in paths:
        if not path.exists():
            continue
        if path.is_file():
            files.append(path)
            continue
        files.extend(candidate for candidate in path.rglob("*") if candidate.is_file())
    return files


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("paths", nargs="+", type=pathlib.Path)
    args = parser.parse_args()

    findings: list[tuple[pathlib.Path, str]] = []
    for path in iter_files(args.paths):
        try:
            text = path.read_text(encoding="utf-8", errors="replace")
        except OSError:
            continue
        for label, pattern in MARKERS:
            if pattern.search(text):
                findings.append((path, label))

    if findings:
        print("Private-key material detected in runtime output:", file=sys.stderr)
        for path, label in findings:
            print(f" - {path}: {label}", file=sys.stderr)
        return 1

    print("Runtime log private-key scan passed.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
