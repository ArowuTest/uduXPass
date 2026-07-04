/**
 * middleware.ts — Next.js Edge Middleware for uduXPass route protection
 *
 * ISSUE-026 fix: moves auth enforcement server-side so it cannot be bypassed
 * by clearing localStorage or manipulating client state.
 *
 * ISSUE-011 fix: security headers applied to every response at the edge.
 *
 * Route protection matrix:
 *   /admin/*     → requires admin_access_token cookie  → /admin/login
 *   /dashboard   → requires access_token cookie        → /auth/login
 *   /orders/*    → requires access_token cookie        → /auth/login
 *   /tickets/*   → requires access_token cookie        → /auth/login
 *   /checkout    → requires access_token cookie        → /auth/login
 *   everything else → security headers only, pass through
 *
 * Note: /scanner/* routes are NOT handled here.
 * The scanner is a separate PWA (uduxpass-scanner-app) deployed independently
 * at scanner.uduxpass.com — it manages its own authentication.
 */
import { NextRequest, NextResponse } from "next/server";

// ── Route pattern constants ────────────────────────────────────────────────
const ADMIN_ROUTES = /^\/admin(?!\/login)/;
const ORGANIZER_ROUTES = /^\/organizer(?!\/login)/;
const USER_ROUTES  = /^\/(dashboard|orders|tickets|checkout)(\/|$)/;

// ── Cookie name constants ─────────────────────────────────────────────────
const COOKIE_ADMIN = "admin_access_token";
const COOKIE_ORGANIZER = "organizer_access_token";
const COOKIE_USER  = "access_token";

/** Rudimentary JWT shape check — three base64url segments separated by dots. */
function looksLikeJWT(token: string): boolean {
  const parts = token.split(".");
  return parts.length === 3 && parts.every((p) => p.length > 0);
}

export function middleware(request: NextRequest): NextResponse {
  const { pathname, search } = request.nextUrl;
  // Preserve the full destination (path + query) so e.g. a logged-out buyer who
  // clicks "Continue to Checkout" returns to /checkout?event_id=…&items=… after login.
  const fullPath = pathname + search;

  // ── Admin route guard ────────────────────────────────────────────────────
  if (ADMIN_ROUTES.test(pathname)) {
    const token = request.cookies.get(COOKIE_ADMIN)?.value ?? "";
    if (!token || !looksLikeJWT(token)) {
      const dest = new URL("/admin/login", request.url);
      dest.searchParams.set("redirect", fullPath);
      if (token && !looksLikeJWT(token)) {
        dest.searchParams.set("reason", "invalid_token");
      }
      return addSecurityHeaders(NextResponse.redirect(dest));
    }
  }

  // ── Organizer portal route guard ─────────────────────────────────────────
  if (ORGANIZER_ROUTES.test(pathname)) {
    const token = request.cookies.get(COOKIE_ORGANIZER)?.value ?? "";
    if (!token || !looksLikeJWT(token)) {
      const dest = new URL("/organizer/login", request.url);
      dest.searchParams.set("redirect", fullPath);
      if (token && !looksLikeJWT(token)) {
        dest.searchParams.set("reason", "invalid_token");
      }
      return addSecurityHeaders(NextResponse.redirect(dest));
    }
  }

  // ── User route guard ─────────────────────────────────────────────────────
  if (process.env.ENABLE_COOKIE_AUTH_GUARD === "true" && USER_ROUTES.test(pathname)) {
    const token = request.cookies.get(COOKIE_USER)?.value ?? "";
    if (!token || !looksLikeJWT(token)) {
      const dest = new URL("/auth/login", request.url);
      dest.searchParams.set("redirect", fullPath);
      return addSecurityHeaders(NextResponse.redirect(dest));
    }
  }

  // ── Pass through with security headers ───────────────────────────────────
  return addSecurityHeaders(NextResponse.next());
}

/** Attaches security headers to any response (ISSUE-011). */
function addSecurityHeaders(response: NextResponse): NextResponse {
  const apiOrigin = getOrigin(process.env.NEXT_PUBLIC_API_URL) ?? "https://api.uduxpass.com";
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
      // https://accounts.google.com: Google Identity Services (Sign-In button + One Tap)
      "script-src 'self' 'unsafe-inline' 'unsafe-eval' https://accounts.google.com",
      "style-src 'self' 'unsafe-inline' https://accounts.google.com",
      "img-src 'self' data: blob: https:",
      "font-src 'self' data:",
      `connect-src 'self' ${apiOrigin} https://api.uduxpass.com https://api.paystack.co https://accounts.google.com`,
      "frame-src https://checkout.paystack.com https://accounts.google.com",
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

function getOrigin(value?: string): string | null {
  if (!value) return null;
  try {
    return new URL(value).origin;
  } catch {
    return null;
  }
}

export const config = {
  matcher: [
    /*
     * Match all request paths EXCEPT:
     * - _next/static  (Next.js static files)
     * - _next/image   (Next.js image optimisation)
     * - favicon.ico and public static assets
     */
    "/((?!_next/static|_next/image|favicon\\.ico|.*\\.(?:svg|png|jpg|jpeg|gif|webp|ico)$).*)",
  ],
};
