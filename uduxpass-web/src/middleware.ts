/**
 * Next.js Edge Middleware for response security headers.
 *
 * Authentication is enforced by the Go API, which verifies signed, unexpired
 * audience-specific JWTs on every protected request. The previous edge guards
 * only shape-checked JavaScript-readable bearer cookies; they could not verify a
 * signature or expiry and increased XSS impact. Portal access tokens now remain
 * in memory and refresh through backend-managed HttpOnly cookies.
 */
import { NextRequest, NextResponse } from "next/server";

export function middleware(_request: NextRequest): NextResponse {
  return addSecurityHeaders(NextResponse.next());
}

function addSecurityHeaders(response: NextResponse): NextResponse {
  const apiOrigin = getOrigin(process.env.NEXT_PUBLIC_API_URL) ?? "https://api.uduxpass.com";
  response.headers.set("X-Frame-Options", "DENY");
  response.headers.set("X-Content-Type-Options", "nosniff");
  response.headers.set("Referrer-Policy", "strict-origin-when-cross-origin");
  response.headers.set(
    "Permissions-Policy",
    "camera=(), microphone=(), geolocation=(), payment=(self)",
  );
  response.headers.set(
    "Content-Security-Policy",
    [
      "default-src 'self'",
      // Next.js and Google Identity Services currently require inline bootstrap
      // scripts. unsafe-eval is intentionally excluded from production policy.
      "script-src 'self' 'unsafe-inline' https://accounts.google.com",
      "style-src 'self' 'unsafe-inline' https://accounts.google.com",
      "img-src 'self' data: blob: https:",
      "font-src 'self' data:",
      `connect-src 'self' ${apiOrigin} https://api.uduxpass.com https://api.paystack.co https://accounts.google.com`,
      "frame-src https://checkout.paystack.com https://accounts.google.com",
      "frame-ancestors 'none'",
      "base-uri 'self'",
      "form-action 'self'",
      "object-src 'none'",
    ].join("; "),
  );
  if (process.env.NODE_ENV === "production") {
    response.headers.set(
      "Strict-Transport-Security",
      "max-age=31536000; includeSubDomains; preload",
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
    "/((?!_next/static|_next/image|favicon\\.ico|.*\\.(?:svg|png|jpg|jpeg|gif|webp|ico)$).*)",
  ],
};
