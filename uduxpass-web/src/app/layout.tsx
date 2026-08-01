import type { Metadata, Viewport } from "next";
import { Inter } from "next/font/google";
import { headers } from "next/headers";
import { Toaster } from "sonner";
import CsrfBridge from "@/components/security/CsrfBridge";
import "@/styles/globals.css";

const inter = Inter({
  subsets: ["latin"],
  variable: "--font-inter",
  display: "swap",
});

export const metadata: Metadata = {
  title: { default: "uduXPass — Premium Concert Ticketing", template: "%s | uduXPass" },
  description: "Africa's premier event ticketing platform. Buy tickets to concerts, festivals, and live events. Secure QR delivery, pay with MoMo or card.",
  keywords: ["event tickets", "concert tickets", "Nigeria", "Africa", "uduXPass", "live events", "Lagos", "Abuja", "festival tickets"],
  metadataBase: new URL(process.env.NEXT_PUBLIC_APP_URL ?? "https://uduxpass.com"),
  openGraph: {
    type: "website",
    siteName: "uduXPass",
    images: [{ url: "/og-image.jpg", width: 1200, height: 630 }],
  },
  twitter: { card: "summary_large_image" },
  icons: { icon: "/favicon.ico", apple: "/apple-touch-icon.png" },
  manifest: "/manifest.json",
};

export const viewport: Viewport = {
  themeColor: [{ media: "(prefers-color-scheme: dark)", color: "#0a0a0f" }],
  width: "device-width",
  initialScale: 1,
  maximumScale: 5,
};

// A per-request nonce cannot be attached to statically generated framework scripts.
// Reading request headers opts the entire application tree into dynamic rendering so
// Next.js can propagate the Proxy-generated nonce to its runtime and page bundles.
export default async function RootLayout({ children }: { children: React.ReactNode }) {
  const nonce = (await headers()).get("x-nonce") ?? undefined;

  return (
    <html lang="en" className="dark" suppressHydrationWarning>
      <head>
        {/* A non-secret deployment marker lets smoke tests wait for the exact
            Vercel revision instead of racing a previous healthy deployment. */}
        <meta
          name="uduxpass-build-revision"
          content={process.env.VERCEL_GIT_COMMIT_SHA ?? process.env.GITHUB_SHA ?? "local"}
        />
        {/* No-flash theme init: set data-theme before first paint from the saved
            choice (default dark — the brand is dark-first). */}
        <script
          nonce={nonce}
          dangerouslySetInnerHTML={{
            __html: `(function(){try{var t=localStorage.getItem('uxpass-theme');if(t!=='light'&&t!=='dark'){t='dark';}document.documentElement.setAttribute('data-theme',t);}catch(e){document.documentElement.setAttribute('data-theme','dark');}})();`,
          }}
        />
      </head>
      <body className={`${inter.variable} bg-[var(--color-bg-primary)] text-[var(--color-text-primary)] antialiased`}>
        <CsrfBridge />
        {children}
        <Toaster
          richColors
          position="top-right"
          toastOptions={{ duration: 4000 }}
        />
      </body>
    </html>
  );
}
