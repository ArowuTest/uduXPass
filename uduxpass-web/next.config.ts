import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  /* ── Standalone output for Docker ────────────────────────────────── */
  output: "standalone",

  /* ── Images ──────────────────────────────────────────────────────── */
  images: {
    remotePatterns: [
      { protocol: "https", hostname: "images.unsplash.com" },
      { protocol: "https", hostname: "res.cloudinary.com" },
      { protocol: "https", hostname: "storage.googleapis.com" },
    ],
    formats: ["image/avif", "image/webp"],
  },

  /* ── Security headers ─────────────────────────────────────────────── */
  async headers() {
    return [
      {
        source: "/(.*)",
        headers: [
          { key: "X-Frame-Options",           value: "DENY" },
          { key: "X-Content-Type-Options",     value: "nosniff" },
          { key: "X-XSS-Protection",           value: "1; mode=block" },
          { key: "Referrer-Policy",            value: "strict-origin-when-cross-origin" },
          { key: "Permissions-Policy",         value: "camera=(self), microphone=(), geolocation=()" },
          { key: "Strict-Transport-Security",  value: "max-age=31536000; includeSubDomains" },
          {
            key: "Content-Security-Policy",
            value: [
              "default-src 'self'",
              // Next.js requires 'unsafe-inline' for styles and inline scripts during hydration
              // Google Identity Services (Sign-In) loads its client script from accounts.google.com
              "script-src 'self' 'unsafe-inline' 'unsafe-eval' https://accounts.google.com https://accounts.google.com/gsi/client",
              "style-src 'self' 'unsafe-inline' https://fonts.googleapis.com https://accounts.google.com",
              "font-src 'self' https://fonts.gstatic.com",
              // Images: self, data URIs (QR codes), blob (camera), approved CDNs, Google avatars
              "img-src 'self' data: blob: https://images.unsplash.com https://res.cloudinary.com https://storage.googleapis.com https://*.googleusercontent.com https://accounts.google.com",
              // API calls + Paystack payment page + Google Identity Services
              // Includes both the Render deployment URL and the future custom domain
              "connect-src 'self' https://uduxpass-api.onrender.com https://api.uduxpass.com https://*.paystack.com wss://uduxpass-api.onrender.com wss://api.uduxpass.com https://accounts.google.com",
              // Paystack embedded checkout + Google Maps embed (FE-009) + promo video embeds + Google Sign-In button/One Tap
              "frame-src https://checkout.paystack.com https://maps.google.com https://www.google.com https://www.youtube.com https://www.youtube-nocookie.com https://player.vimeo.com https://accounts.google.com",
              "media-src 'none'",
              "object-src 'none'",
              "base-uri 'self'",
              "form-action 'self' https://checkout.paystack.com",
              "frame-ancestors 'none'",
              "upgrade-insecure-requests",
            ].join("; "),
          },
        ],
      },
      /* ── Scanner PWA: allow camera via Feature-Policy ─────────── */
      {
        source: "/scanner/(.*)",
        headers: [
          { key: "Permissions-Policy", value: "camera=(self)" },
        ],
      },
    ];
  },

  /* ── Rewrites — proxy /api/v1 to backend ─────────────────────────── */
  async rewrites() {
    const apiBase = process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080";
    return [
      {
        source: "/api/v1/:path*",
        destination: `${apiBase}/api/v1/:path*`,
      },
    ];
  },

  /* ── Experimental ─────────────────────────────────────────────────── */
  experimental: {
    optimizePackageImports: ["lucide-react", "recharts"],
  },

  /* ── Environment ──────────────────────────────────────────────────── */
  env: {
    NEXT_PUBLIC_APP_NAME:    "uduXPass",
    NEXT_PUBLIC_APP_VERSION: "1.0.0",
  },
};

export default nextConfig;
