from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old!r}")
    file.write_text(text.replace(old, new, 1))


# Admin readiness is derived from public route / memory token / async refresh.
# Only the refresh promise callback mutates component state.
admin = "uduxpass-web/src/app/admin/layout.tsx"
replace_once(
    admin,
    '  const [sessionReady, setSessionReady] = useState(pathname === "/admin/login");',
    '  const [refreshReady, setRefreshReady] = useState(false);\n  const sessionReady = pathname === "/admin/login" || Boolean(adminToken) || refreshReady;',
)
replace_once(
    admin,
    '''    if (pathname === "/admin/login") {
      setSessionReady(true);
      return () => { cancelled = true; };
    }
    if (adminToken) {
      setSessionReady(true);
      return () => { cancelled = true; };
    }
    setSessionReady(false);''',
    '''    if (pathname === "/admin/login" || adminToken) {
      return () => { cancelled = true; };
    }''',
)
replace_once(admin, '        setSessionReady(true);', '        setRefreshReady(true);')

# Organizer login is public, while forced password change hides portal chrome
# only after its HttpOnly-cookie session has been restored.
path = "uduxpass-web/src/app/organizer/layout.tsx"
replace_once(
    path,
    '  const publicPortalPath = pathname === "/organizer/login" || pathname === "/organizer/change-password";',
    '  const publicPortalPath = pathname === "/organizer/login";\n  const hidePortalChrome = pathname === "/organizer/change-password";',
)
replace_once(
    path,
    '  const [sessionReady, setSessionReady] = useState(publicPortalPath);',
    '  const [refreshReady, setRefreshReady] = useState(false);\n  const sessionReady = publicPortalPath || Boolean(organizerToken) || refreshReady;',
)
replace_once(
    path,
    '''    if (publicPortalPath) {
      setSessionReady(true);
      return () => { cancelled = true; };
    }
    if (organizerToken) {
      setSessionReady(true);
      return () => { cancelled = true; };
    }
    setSessionReady(false);''',
    '''    if (publicPortalPath || organizerToken) {
      return () => { cancelled = true; };
    }''',
)
replace_once(path, '        setSessionReady(true);', '        setRefreshReady(true);')
replace_once(
    path,
    '''  if (publicPortalPath) return <>{children}</>;
  if (!sessionReady) {
    return <div className="min-h-screen grid place-items-center bg-[#0a0a1a] text-[#94a3b8]">Verifying session…</div>;
  }''',
    '''  if (publicPortalPath) return <>{children}</>;
  if (!sessionReady) {
    return <div className="min-h-screen grid place-items-center bg-[#0a0a1a] text-[#94a3b8]">Verifying session…</div>;
  }
  if (hidePortalChrome) return <>{children}</>;''',
)
replace_once(
    path,
    '  if (pathname === "/organizer/login" || pathname === "/organizer/change-password") return <>{children}</>;\n',
    '',
)
