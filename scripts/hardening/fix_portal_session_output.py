from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old!r}")
    file.write_text(text.replace(old, new, 1))


path = "uduxpass-web/src/app/organizer/layout.tsx"
replace_once(
    path,
    '  const publicPortalPath = pathname === "/organizer/login" || pathname === "/organizer/change-password";',
    '  const publicPortalPath = pathname === "/organizer/login";\n  const hidePortalChrome = publicPortalPath || pathname === "/organizer/change-password";',
)
replace_once(
    path,
    '  if (publicPortalPath) return <>{children}</>;',
    '  if (hidePortalChrome) return <>{children}</>;',
)
replace_once(
    path,
    '  if (pathname === "/organizer/login" || pathname === "/organizer/change-password") return <>{children}</>;\n',
    '',
)
