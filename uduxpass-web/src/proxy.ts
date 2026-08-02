import { NextRequest, NextResponse } from "next/server";

function configuredAPIConnectSources(): string[] {
  const raw = process.env.NEXT_PUBLIC_API_URL?.trim();
  if (!raw) return [];

  try {
    const url = new URL(raw);
    if (url.protocol !== "https:" && url.protocol !== "http:") return [];

    const sources = new Set<string>([url.origin]);
    const websocketProtocol = url.protocol === "https:" ? "wss:" : "ws:";
    sources.add(`${websocketProtocol}//${url.host}`);
    return [...sources];
  } catch {
    return [];
  }
}

function buildContentSecurityPolicy(nonce: string): string {
  const development = process.env.NODE_ENV !== "production";
  const apiConnectSources = configuredAPIConnectSources().join(" ");
  return [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${development ? " 'unsafe-eval'" : ""} https://accounts.google.com`,
    `style-src 'self' 'nonce-${nonce}' https://fonts.googleapis.com https://accounts.google.com`,
    // Google Identity Services and framework/component runtimes create style
    // elements dynamically without access to the request nonce. Scope the inline
    // exception to CSS elements/attributes only; script-src remains nonce-based.
    "style-src-elem 'self' 'unsafe-inline' https://fonts.googleapis.com https://accounts.google.com",
    "style-src-attr 'unsafe-inline'",
    "font-src 'self' https://fonts.gstatic.com",
    "img-src 'self' data: blob: https://images.unsplash.com https://res.cloudinary.com https://storage.googleapis.com https://*.googleusercontent.com https://accounts.google.com",
    `connect-src 'self' ${apiConnectSources} https://uduxpass-api.onrender.com https://api.uduxpass.com https://*.paystack.com wss://uduxpass-api.onrender.com wss://api.uduxpass.com https://accounts.google.com`.replace(/\s+/g, " "),
    "frame-src https://checkout.paystack.com https://maps.google.com https://www.google.com https://www.youtube.com https://www.youtube-nocookie.com https://player.vimeo.com https://accounts.google.com",
    "media-src 'none'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self' https://checkout.paystack.com",
    "frame-ancestors 'none'",
    "upgrade-insecure-requests",
  ].join("; ");
}

export function proxy(request: NextRequest) {
  const nonce = btoa(crypto.randomUUID());
  const requestId = request.headers.get("x-request-id") ?? crypto.randomUUID();
  const csp = buildContentSecurityPolicy(nonce);
  const requestHeaders = new Headers(request.headers);
  requestHeaders.set("x-nonce", nonce);
  requestHeaders.set("x-request-id", requestId);
  requestHeaders.set("Content-Security-Policy", csp);

  const response = NextResponse.next({ request: { headers: requestHeaders } });
  response.headers.set("Content-Security-Policy", csp);
  response.headers.set("x-request-id", requestId);
  return response;
}

export const config = {
  matcher: [
    { source: "/((?!api|v1|_next/static|_next/image|favicon.ico).*)", missing: [
      { type: "header", key: "next-router-prefetch" },
      { type: "header", key: "purpose", value: "prefetch" },
    ] },
  ],
};
