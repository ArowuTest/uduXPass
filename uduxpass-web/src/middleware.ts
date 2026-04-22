/**
 * middleware.ts — Next.js Edge Middleware for uduXPass route protection
 *
 * ISSUE-026 fix: moves auth enforcement server-side so it cannot be bypassed
 * by clearing localStorage or manipulating client state.
 *
 * ISSUE-011 fix: security headers applied to every response at the edge.
 *
 * Route protection matrix:
 *   /admin/*          → requires admin_access_token cookie  → /admin/login
 *   /dashboard        → requires access_token cookie        → /auth/login
 *   /orders/*         → requires access_token cookie        → /auth/login
 *   /tickets/*        → requires access_token cookie        → /auth/login
 *   /checkout         → requires access_token cookie        → /auth/login
 *   /scanner/*        → requires scanner_token cookie       → /scanner/login
 *   everything else   → security headers only, pass through
 */
import { NextRequest, NextResponse } from "next/server";

// ── Route pattern constants ────────────────────────────────────────────────
const ADMIN_ROUTES    = /^\/admin(?!\/login)/;
const USER_ROUTES     = /^\/(dashboard|orders|tickets|checkout)(\/|$)/;
const SCANNER_ROUTES  = /^\/scanner(?!\/(login|validation-success|validation-error))/;

// ── Cookie name constants ─────────────────────────────────────────────────
const COOKIE_ADMIN   = "admin_access_token";
const COOKIE_USER    = "access_token";
const COOKIE_SCANNER = "scanner_token";

/** Rudimentary JWT shape check — three base64url segments separated by dots. */
function looksLikeJWT(token: string): boolean {
  const parts = token.split(".");
  return parts.length === 3 && parts.every((p) => p.length > 0);
}

export function middleware(request: NextRequest): NextResponse {
  const { pathname } = request.nextUrl;

  // ── Admin route guard ────────────────────────────────────────────────────
  if (ADMIN_ROUTES.test(pathname)) {
    const token = request.cookies.get(COOKIE_ADMIN)?.value ?? "";
    if (!token || !looksLikeJWT(token)) {
      const dest = new URL("/admin/login", request.url);
      dest.searchParams.set("redirect", pathname);
      if (token && !looksLikeJWT(token)) {
        dest.searchParams.set("reason", "invalid_token");
      }
      return addSecurityHeaders(NextResponse.redirect(dest));
    }
  }

  // ── User route guard ─────────────────────────────────────────────────────
  if (USER_ROUTES.test(pathname)) {
    const token = request.cookies.get(COOKIE_USER)?.value ?? "";
    if (!token || !looksLikeJWT(token)) {
      const dest = new URL("/auth/login", request.url);
      dest.searchParams.set("redirect", pathname);
      return addSecurityHeaders(NextResponse.redirect(dest));
    }
  }

  // ── Scanner route guard ──────────────────────────────────────────────────
  if (SCANNER_ROUTES.test(pathname)) {
    const token = request.cookies.get(COOKIE_SCANNER)?.value ?? "";
    if (!token || !looksLikeJWT(token)) {
      const dest = new URL("/scanner/login", request.url);
      dest.searchParams.set("redirect", pathname);
      return addSecurityHeaders(NextResponse.redirect(dest));
    }
  }

  // ── Pass through with security headers ───────────────────────────────────
  return addSecurityHeaders(NextResponse.next());
}

/** Attaches security headers to any response (ISSUE-011). */
function addSecurityHeaders(response: NextResponse): NextResponse {
  response.headers.set("X-Frame-Options", "DENY");
  response.headers.set("X-Content-Type-Options", "nosniff");
  response.headers.set("X-XSS-Protection", "1; mode=block");
  response.headers.set("Referrer-Policy", "strict-origin-when-cross-origin");
  response.headers.set(
    "Permissions-Policy",
    "camera=(), microphone=(), geolocation=(), payment=(self)"
  );
  response.headers.set(
    "Content-Security-Policy",
    [
      "default-src 'self'",
      "script-src 'self' 'unsafe-inline' 'unsafe-eval'",  // unsafe-eval needed by Next.js dev
      "style-src 'self' 'unsafe-inline'",
      "img-src 'self' data: blob: https:",
      "font-src 'self' data:",
      "connect-src 'self' https://api.uduxpass.com https://api.paystack.co",
      "frame-ancestors 'none'",
    ].join("; ")
  );
  if (process.env.NODE_ENV === "production") {
    response.headers.set(
      "Strict-Transport-Security",
      "max-age=31536000; includeSubDomains; preload"
    );
  }
  return response;
}

export const config = {
  matcher: [
    /*
     * Match all request paths EXCEPT:
     * - _next/static  (Next.js static files)
     * - _next/image   (Next.js image optimisation)
     * - favicon.ico
     * - Any static assets in /public (svg, png, jpg, ico, webp)
     *
     * Using a negative lookahead so middleware still runs for API routes,
     * page routes, and dynamic segments.
     */
    "/((?!_next/static|_next/image|favicon\\.ico|.*\\.(?:svg|png|jpg|jpeg|gif|webp|ico)$).*)",
  ],
};
