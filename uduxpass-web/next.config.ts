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
          // Google Identity Services uses popup postMessage. This preserves
          // opener isolation while allowing the authenticated popup to report
          // its credential back to the application window.
          { key: "Cross-Origin-Opener-Policy", value: "same-origin-allow-popups" },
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
    const apiOrigin = (process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080")
      .replace(/\/(?:api\/)?v1\/?$/, "")
      .replace(/\/$/, "");
    return [
      {
        source: "/api/v1/:path*",
        destination: `${apiOrigin}/v1/:path*`,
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
