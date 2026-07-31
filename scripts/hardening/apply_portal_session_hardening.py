from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old[:120]!r}")
    file.write_text(text.replace(old, new, 1))


def replace_between(path: str, start: str, end: str, replacement: str) -> None:
    file = Path(path)
    text = file.read_text()
    start_index = text.find(start)
    if start_index < 0:
        raise SystemExit(f"{path}: start marker not found: {start!r}")
    end_index = text.find(end, start_index)
    if end_index < 0:
        raise SystemExit(f"{path}: end marker not found: {end!r}")
    file.write_text(text[:start_index] + replacement + text[end_index:])


# ── Backend response models ──────────────────────────────────────────────────
replace_once(
    "backend/internal/usecases/admin/admin_auth_service.go",
    'RefreshToken string              `json:"refresh_token"`',
    'RefreshToken string              `json:"refresh_token,omitempty"`',
)
replace_once(
    "backend/internal/usecases/organizer/organizer_auth_service.go",
    'RefreshToken string                  `json:"refresh_token"`',
    'RefreshToken string                  `json:"refresh_token,omitempty"`',
)

# ── Admin handler: cookie-first login/refresh ─────────────────────────────────
admin_handler = "backend/internal/interfaces/http/handlers/admin_handler_extended.go"
replace_once(
    admin_handler,
    '''\tresponse, err := h.adminAuthService.Login(c.Request.Context(), &req)
\tif err != nil {
\t\thandleError(c, err)
\t\treturn
\t}

\tc.JSON(http.StatusOK, gin.H{
\t\t"success": true,
\t\t"data":    response,
\t})''',
    '''\tresponse, err := h.adminAuthService.Login(c.Request.Context(), &req)
\tif err != nil {
\t\thandleError(c, err)
\t\treturn
\t}

\tSetAdminRefreshTokenCookie(c, response.RefreshToken)
\tif ShouldSuppressPortalRefreshTokenBody(c) {
\t\tresponse.RefreshToken = ""
\t}
\tc.JSON(http.StatusOK, gin.H{
\t\t"success": true,
\t\t"data":    response,
\t})''',
)
old_admin_refresh = '''// RefreshToken handles admin token refresh requests
func (h *AdminHandlerExtended) RefreshToken(c *gin.Context) {
\tvar req struct {
\t\tRefreshToken string `json:"refresh_token" binding:"required"`
\t}
\tif err := c.ShouldBindJSON(&req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{
\t\t\t"error":   "Invalid request",
\t\t\t"message": "internal server error",
\t\t})
\t\treturn
\t}
\trefreshReq := &admin.RefreshTokenRequest{
\t\tRefreshToken: req.RefreshToken,
\t}
\tresponse, err := h.adminAuthService.RefreshToken(c.Request.Context(), refreshReq)
\tif err != nil {
\t\tc.JSON(http.StatusUnauthorized, gin.H{
\t\t\t"error":   "Token refresh failed",
\t\t\t"message": "internal server error",
\t\t})
\t\treturn
\t}
\tc.JSON(http.StatusOK, gin.H{
\t\t"success": true,
\t\t"data":    response,
\t})
}
'''
new_admin_refresh = '''// RefreshToken handles admin token refresh requests. Browser clients use the
// HttpOnly admin_refresh_token cookie; non-browser integrations may send JSON.
func (h *AdminHandlerExtended) RefreshToken(c *gin.Context) {
\trefreshToken := ReadAdminRefreshToken(c)
\tif refreshToken == "" {
\t\tvar req struct {
\t\t\tRefreshToken string `json:"refresh_token"`
\t\t}
\t\t_ = c.ShouldBindJSON(&req)
\t\trefreshToken = req.RefreshToken
\t}
\tif refreshToken == "" {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token required"})
\t\treturn
\t}

\tresponse, err := h.adminAuthService.RefreshToken(c.Request.Context(), &admin.RefreshTokenRequest{RefreshToken: refreshToken})
\tif err != nil {
\t\tClearAdminRefreshTokenCookie(c)
\t\tc.JSON(http.StatusUnauthorized, gin.H{
\t\t\t"error":   "Token refresh failed",
\t\t\t"message": "invalid or expired refresh token",
\t\t})
\t\treturn
\t}
\tSetAdminRefreshTokenCookie(c, response.RefreshToken)
\tif ShouldSuppressPortalRefreshTokenBody(c) {
\t\tresponse.RefreshToken = ""
\t}
\tc.JSON(http.StatusOK, gin.H{"success": true, "data": response})
}
'''
replace_once(admin_handler, old_admin_refresh, new_admin_refresh)

# ── Organizer handler: cookie-first login/refresh + logout ───────────────────
organizer_handler = "backend/internal/interfaces/http/handlers/organizer_handler.go"
replace_once(
    organizer_handler,
    '''\tresp, err := h.authService.Login(c.Request.Context(), req.Email, req.Password)
\tif err != nil {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid email or password"})
\t\treturn
\t}
\tc.JSON(http.StatusOK, gin.H{"success": true, "data": resp})''',
    '''\tresp, err := h.authService.Login(c.Request.Context(), req.Email, req.Password)
\tif err != nil {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid email or password"})
\t\treturn
\t}
\tSetOrganizerRefreshTokenCookie(c, resp.RefreshToken)
\tif ShouldSuppressPortalRefreshTokenBody(c) {
\t\tresp.RefreshToken = ""
\t}
\tc.JSON(http.StatusOK, gin.H{"success": true, "data": resp})''',
)
old_org_refresh = '''func (h *OrganizerHandler) RefreshToken(c *gin.Context) {
\tvar req struct {
\t\tRefreshToken string `json:"refresh_token" binding:"required"`
\t}
\tif err := c.ShouldBindJSON(&req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "refresh_token is required"})
\t\treturn
\t}
\tresp, err := h.authService.RefreshToken(c.Request.Context(), req.RefreshToken)
\tif err != nil {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired refresh token"})
\t\treturn
\t}
\tc.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}
'''
new_org_refresh = '''func (h *OrganizerHandler) RefreshToken(c *gin.Context) {
\trefreshToken := ReadOrganizerRefreshToken(c)
\tif refreshToken == "" {
\t\tvar req struct {
\t\t\tRefreshToken string `json:"refresh_token"`
\t\t}
\t\t_ = c.ShouldBindJSON(&req)
\t\trefreshToken = req.RefreshToken
\t}
\tif refreshToken == "" {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token required"})
\t\treturn
\t}
\tresp, err := h.authService.RefreshToken(c.Request.Context(), refreshToken)
\tif err != nil {
\t\tClearOrganizerRefreshTokenCookie(c)
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired refresh token"})
\t\treturn
\t}
\tSetOrganizerRefreshTokenCookie(c, resp.RefreshToken)
\tif ShouldSuppressPortalRefreshTokenBody(c) {
\t\tresp.RefreshToken = ""
\t}
\tc.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}
'''
replace_once(organizer_handler, old_org_refresh, new_org_refresh)

# ── Routes: throttle admin auth and clear HttpOnly cookies on logout ─────────
server = "backend/internal/interfaces/http/server/server.go"
replace_once(
    server,
    '''\t\t\torganizerAuth := organizer.Group("/auth")
\t\t\torganizerAuth.Use(middleware.AuthRateLimit())
\t\t\t{''',
    '''\t\t\torganizerAuth := organizer.Group("/auth")
\t\t\torganizerAuth.Use(middleware.AuthRateLimit())
\t\t\t{
\t\t\t\torganizerAuth.POST("/logout", s.handleOrganizerPortalLogout)''',
)
replace_once(
    server,
    '''\t\t\tadminAuth := admin.Group("/auth")
\t\t\t{''',
    '''\t\t\tadminAuth := admin.Group("/auth")
\t\t\tadminAuth.Use(middleware.AuthRateLimit())
\t\t\t{''',
)
replace_once(
    server,
    '''\t\t\t\tadminAuthProtected.POST("/logout", s.adminHandler.Logout)''',
    '''\t\t\t\tadminAuthProtected.POST("/logout", s.handleAdminPortalLogout)''',
)

# ── Browser API client: principal-specific memory token + HttpOnly refresh ───
api_path = "uduxpass-web/src/api/index.ts"
new_interceptors = '''type Principal = "user" | "admin" | "organizer";

type RefreshWaiter = {
  resolve: (token: string) => void;
  reject: (error: unknown) => void;
};

const refreshState: Record<Principal, { active: boolean; queue: RefreshWaiter[] }> = {
  user: { active: false, queue: [] },
  admin: { active: false, queue: [] },
  organizer: { active: false, queue: [] },
};

export const api: AxiosInstance = axios.create({
  baseURL: API_PREFIX,
  withCredentials: true,
  headers: { "Content-Type": "application/json" },
  timeout: 15_000,
});

function principalForURL(url: string): Principal {
  if (url.startsWith("/admin/") || url === "/admin") return "admin";
  if (url.startsWith("/organizer/") || url === "/organizer") return "organizer";
  return "user";
}

function tokenForPrincipal(principal: Principal): string | null {
  const state = useAuthStore.getState();
  if (principal === "admin") return state.adminToken;
  if (principal === "organizer") return state.organizerToken;
  return state.accessToken;
}

function setPrincipalToken(principal: Principal, token: string): void {
  const state = useAuthStore.getState();
  if (principal === "admin") state.setAdminToken(token);
  else if (principal === "organizer") state.setOrganizerToken(token);
  else state.setAccessToken(token);
}

function clearPrincipal(principal: Principal): void {
  const state = useAuthStore.getState();
  if (principal === "admin") state.clearAdmin();
  else if (principal === "organizer") state.clearOrganizer();
  else state.clear();
}

function settleRefreshQueue(principal: Principal, token: string | null, error: unknown): void {
  const queue = refreshState[principal].queue.splice(0);
  for (const waiter of queue) token ? waiter.resolve(token) : waiter.reject(error);
}

async function refreshPrincipal(principal: Principal): Promise<string> {
  const endpoint = principal === "admin"
    ? "/admin/auth/refresh"
    : principal === "organizer"
      ? "/organizer/auth/refresh"
      : "/auth/refresh";
  const response = await axios.post(
    `${API_PREFIX}${endpoint}`,
    {},
    { withCredentials: true, headers: { "Content-Type": "application/json" } },
  );
  const token: string | undefined = response.data?.data?.access_token;
  if (!token) throw new Error("refresh response did not contain an access token");
  setPrincipalToken(principal, token);
  return token;
}

api.interceptors.request.use((config: InternalAxiosRequestConfig) => {
  const principal = principalForURL(config.url ?? "");
  const token = tokenForPrincipal(principal);
  if (token) config.headers.Authorization = `Bearer ${token}`;
  return config;
});

api.interceptors.response.use(
  (response) => response,
  async (error: AxiosError) => {
    const original = error.config as InternalAxiosRequestConfig & { _retry?: boolean };
    const responseData = error.response?.data as { code?: string } | undefined;
    const url = original?.url ?? "";
    const principal = principalForURL(url);
    const isLoginRequest = url.includes("/auth/login") || url.includes("/auth/email/login");
    const isRefreshRequest = url.includes("/auth/refresh");
    if (isLoginRequest || isRefreshRequest || responseData?.code === "TOTP_REQUIRED" || responseData?.code === "INVALID_TOTP") {
      return Promise.reject(error);
    }
    if (error.response?.status !== 401 || original._retry) return Promise.reject(error);

    const state = refreshState[principal];
    if (state.active) {
      return new Promise<string>((resolve, reject) => state.queue.push({ resolve, reject }))
        .then((token) => {
          original.headers.Authorization = `Bearer ${token}`;
          return api(original);
        });
    }

    original._retry = true;
    state.active = true;
    try {
      const token = await refreshPrincipal(principal);
      settleRefreshQueue(principal, token, null);
      original.headers.Authorization = `Bearer ${token}`;
      return api(original);
    } catch (refreshError) {
      settleRefreshQueue(principal, null, refreshError);
      clearPrincipal(principal);
      if (typeof window !== "undefined") {
        window.location.href = principal === "admin"
          ? "/admin/login?session=expired"
          : principal === "organizer"
            ? "/organizer/login?session=expired"
            : "/auth/login?session=expired";
      }
      return Promise.reject(refreshError);
    } finally {
      state.active = false;
    }
  },
);

'''
replace_between(api_path, "let isRefreshing = false;", "/* ── Auth endpoints", new_interceptors)
replace_once(
    api_path,
    '''export const adminApi = {
  login:        (email: string, password: string, totp_code?: string) =>
    api.post("/admin/auth/login", { email, password, totp_code }),''',
    '''export const adminApi = {
  login:        (email: string, password: string, totp_code?: string) =>
    api.post("/admin/auth/login", { email, password, totp_code }),
  refresh:      () => api.post("/admin/auth/refresh", {}),
  logout:       () => api.post("/admin/auth/logout", {}),''',
)
replace_once(
    api_path,
    '''  refreshToken: (refresh_token: string) =>
    api.post("/organizer/auth/refresh", { refresh_token }),''',
    '''  refreshToken: () =>
    api.post("/organizer/auth/refresh", {}),
  logout: () =>
    api.post("/organizer/auth/logout", {}),''',
)

# ── Login pages: never mirror bearer/refresh tokens into document.cookie ─────
admin_login = "uduxpass-web/src/app/admin/login/page.tsx"
for _ in range(2):
    replace_once(
        admin_login,
        '''      // GAP-4: Write admin_access_token cookie so Edge Middleware can protect /admin/* routes
      // server-side. HttpOnly=false intentionally — middleware.ts (Edge runtime) needs to read it.
      const maxAge = 24 * 60 * 60; // 24h — matches JWT access token TTL
      const secure = location.protocol === 'https:' ? '; Secure' : '';
      document.cookie = `admin_access_token=${res.data.data.access_token}; path=/; max-age=${maxAge}; SameSite=Strict${secure}`;
      // Persist a human-friendly display name (the JWT carries no name/email claim, so the
      // sidebar would otherwise fall back to the UUID). Display-only, non-sensitive.''',
        '''      // Refresh credentials are set by the API as HttpOnly cookies. Only this
      // non-sensitive display label is persisted in the web origin.
      const maxAge = 24 * 60 * 60;
      const secure = location.protocol === 'https:' ? '; Secure' : '';
      // Persist a human-friendly display name. Display-only, non-sensitive.''',
    )

organizer_login = "uduxpass-web/src/app/organizer/login/page.tsx"
replace_once(
    organizer_login,
    '''      const { access_token, refresh_token, organizer } = res.data.data;
      useAuthStore.getState().setOrganizerToken(access_token);
      // Mirrors the admin cookie pattern — Edge Middleware reads this to guard /organizer/*.
      const maxAge = 24 * 60 * 60;
      const secure = location.protocol === "https:" ? "; Secure" : "";
      document.cookie = `organizer_access_token=${access_token}; path=/; max-age=${maxAge}; SameSite=Strict${secure}`;
      document.cookie = `organizer_refresh_token=${refresh_token}; path=/; max-age=${maxAge}; SameSite=Strict${secure}`;
      document.cookie = `organizer_name=${encodeURIComponent(organizer?.name || "Organizer")}; path=/; max-age=${maxAge}; SameSite=Strict${secure}`;''',
    '''      const { access_token, organizer } = res.data.data;
      useAuthStore.getState().setOrganizerToken(access_token);
      // The refresh token is a backend-managed HttpOnly cookie. Persist only a
      // non-sensitive display label in the web origin.
      const maxAge = 24 * 60 * 60;
      const secure = location.protocol === "https:" ? "; Secure" : "";
      document.cookie = `organizer_name=${encodeURIComponent(organizer?.name || "Organizer")}; path=/; max-age=${maxAge}; SameSite=Strict${secure}`;''',
)

# ── Layouts: bootstrap through HttpOnly refresh before redirecting ────────────
admin_layout = "uduxpass-web/src/app/admin/layout.tsx"
replace_once(admin_layout, 'import { useAuthStore } from "@/store/auth";', 'import { useAuthStore } from "@/store/auth";\nimport { adminApi } from "@/api";')
replace_between(
    admin_layout,
    '''  // Reactively track the admin token from the store.''',
    '''  // Don't render sidebar on login page''',
    '''  const adminToken = useAuthStore((state) => state.adminToken);
  const [sessionReady, setSessionReady] = useState(pathname === "/admin/login");

  useEffect(() => {
    let cancelled = false;
    if (pathname === "/admin/login") {
      setSessionReady(true);
      return () => { cancelled = true; };
    }
    if (adminToken) {
      setSessionReady(true);
      return () => { cancelled = true; };
    }
    setSessionReady(false);
    adminApi.refresh()
      .then((response) => {
        if (cancelled) return;
        const token = response.data?.data?.access_token;
        if (!token) throw new Error("admin refresh token missing");
        useAuthStore.getState().setAdminToken(token);
        setSessionReady(true);
      })
      .catch(() => {
        if (!cancelled) router.replace(`/admin/login?redirect=${encodeURIComponent(pathname)}`);
      });
    return () => { cancelled = true; };
  }, [adminToken, pathname, router]);

  const adminName = useMemo<string>(() => {
    if (!mounted || typeof document === "undefined") return "Admin";
    const named = document.cookie.match(/(?:^|;\\s*)admin_name=([^;]+)/)?.[1];
    if (!named) return "Admin";
    try { return decodeURIComponent(named); } catch { return named; }
  }, [mounted]);

  const handleLogout = async () => {
    try { await adminApi.logout(); } catch { /* local logout still proceeds */ }
    useAuthStore.getState().clearAdmin();
    if (typeof document !== "undefined") {
      document.cookie = "admin_name=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict";
    }
    router.replace("/admin/login");
  };

''',
)
replace_once(
    admin_layout,
    '''  // Don't render sidebar on login page
  if (pathname === "/admin/login") return <>{children}</>;''',
    '''  // Don't render portal chrome on login; hold protected UI until the
  // HttpOnly-cookie refresh has definitively succeeded or failed.
  if (pathname === "/admin/login") return <>{children}</>;
  if (!sessionReady) {
    return <div className="min-h-screen grid place-items-center bg-[#0a0a1a] text-[#94a3b8]">Verifying session…</div>;
  }''',
)

organizer_layout = "uduxpass-web/src/app/organizer/layout.tsx"
replace_once(organizer_layout, 'import { useAuthStore } from "@/store/auth";', 'import { useAuthStore } from "@/store/auth";\nimport { organizerApi } from "@/api";')
replace_between(
    organizer_layout,
    '''  const organizerToken = useAuthStore((s) => s.organizerToken);''',
    '''  if (pathname === "/organizer/login" || pathname === "/organizer/change-password") return <>{children}</>;''',
    '''  const organizerToken = useAuthStore((state) => state.organizerToken);
  const publicPortalPath = pathname === "/organizer/login" || pathname === "/organizer/change-password";
  const [sessionReady, setSessionReady] = useState(publicPortalPath);

  useEffect(() => {
    let cancelled = false;
    if (publicPortalPath) {
      setSessionReady(true);
      return () => { cancelled = true; };
    }
    if (organizerToken) {
      setSessionReady(true);
      return () => { cancelled = true; };
    }
    setSessionReady(false);
    organizerApi.refreshToken()
      .then((response) => {
        if (cancelled) return;
        const token = response.data?.data?.access_token;
        if (!token) throw new Error("organizer refresh token missing");
        useAuthStore.getState().setOrganizerToken(token);
        setSessionReady(true);
      })
      .catch(() => {
        if (!cancelled) router.replace(`/organizer/login?redirect=${encodeURIComponent(pathname)}`);
      });
    return () => { cancelled = true; };
  }, [organizerToken, pathname, publicPortalPath, router]);

  const orgName = useMemo<string>(() => {
    if (!mounted || typeof document === "undefined") return "Organizer";
    const named = document.cookie.match(/(?:^|;\\s*)organizer_name=([^;]+)/)?.[1];
    if (!named) return "Organizer";
    try { return decodeURIComponent(named); } catch { return named; }
  }, [mounted]);

  const handleLogout = async () => {
    try { await organizerApi.logout(); } catch { /* local logout still proceeds */ }
    useAuthStore.getState().clearOrganizer();
    if (typeof document !== "undefined") {
      document.cookie = "organizer_name=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict";
    }
    router.replace("/organizer/login");
  };

  if (publicPortalPath) return <>{children}</>;
  if (!sessionReady) {
    return <div className="min-h-screen grid place-items-center bg-[#0a0a1a] text-[#94a3b8]">Verifying session…</div>;
  }
''',
)
